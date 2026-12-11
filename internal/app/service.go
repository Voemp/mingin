package app

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"

	"mingin/internal/atrust"
	"mingin/internal/routing"
	"mingin/internal/store"
)

type Secrets interface {
	Get(key string) ([]byte, error)
	Set(key string, value []byte) error
	Delete(key string) error
}

type Session interface {
	Resources() []routing.Resource
	DialContext(context.Context, string, string) (net.Conn, error)
	Close() error
}

type Connector func(context.Context, atrust.Settings, func(context.Context, atrust.Challenge) (atrust.Answer, error)) (Session, error)

type Status string

const (
	Offline    Status = "未连接"
	Connecting Status = "正在登录"
	Online     Status = "已连接"
)

type ProfileState struct {
	store.Profile
	Status    Status
	Problem   string
	Resources []routing.Resource
	Pending   *Prompt
}

type Prompt struct {
	ID        uint64
	Challenge atrust.Challenge
}

type State struct {
	Profiles []ProfileState
	Conflict *routing.Conflict
}

type connection struct {
	cancel     context.CancelFunc
	session    Session
	resources  []routing.Resource
	status     Status
	problem    string
	prompt     *Prompt
	answer     chan atrust.Answer
	resume     []byte
	passphrase string
}

type Service struct {
	mu          sync.Mutex
	path        string
	config      store.Config
	secrets     Secrets
	connect     Connector
	changed     chan struct{}
	connections map[string]*connection
	routes      *routing.Snapshot
	conflict    *routing.Conflict
	flows       map[*flow]struct{}
	nextPrompt  uint64
	workers     sync.WaitGroup
	closed      bool
}

func Open(path string, secrets Secrets, connect Connector) (*Service, error) {
	config, err := store.Load(path)
	if err != nil {
		return nil, err
	}
	if connect == nil {
		connect = func(ctx context.Context, settings atrust.Settings, ask func(context.Context, atrust.Challenge) (atrust.Answer, error)) (Session, error) {
			return atrust.Connect(ctx, settings, ask)
		}
	}
	s := &Service{path: path, config: config, secrets: secrets, connect: connect, changed: make(chan struct{}, 1), connections: make(map[string]*connection), flows: make(map[*flow]struct{})}
	s.rebuildLocked()
	return s, nil
}

func (s *Service) Changes() <-chan struct{} { return s.changed }

func (s *Service) signalLocked() {
	select {
	case s.changed <- struct{}{}:
	default:
	}
}

func (s *Service) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	state := State{Profiles: make([]ProfileState, 0, len(s.config.Profiles))}
	for _, profile := range s.config.Profiles {
		profile.Disabled = maps.Clone(profile.Disabled)
		view := ProfileState{Profile: profile, Status: Offline}
		if current := s.connections[profile.ID]; current != nil {
			view.Status, view.Problem = current.status, current.problem
			view.Resources = slices.Clone(current.resources)
			if current.prompt != nil {
				prompt := *current.prompt
				prompt.Challenge.Image = slices.Clone(prompt.Challenge.Image)
				view.Pending = &prompt
			}
		}
		state.Profiles = append(state.Profiles, view)
	}
	if s.conflict != nil {
		copy := *s.conflict
		copy.Candidates = slices.Clone(copy.Candidates)
		state.Conflict = &copy
	}
	return state
}

// IPv4Routes returns a copy of the currently active IPv4 TCP route set.
// Callers can use the immutable snapshot while starting a data-plane entry
// point without holding the service lock.
func (s *Service) IPv4Routes() []netip.Prefix {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.routes == nil {
		return nil
	}
	return s.routes.IPv4Routes()
}

func (s *Service) profileIndex(id string) int {
	return slices.IndexFunc(s.config.Profiles, func(profile store.Profile) bool { return profile.ID == id })
}

func (s *Service) SaveProfile(profile store.Profile) error {
	profile.Name = strings.TrimSpace(profile.Name)
	profile.Gateway = strings.TrimSpace(profile.Gateway)
	if profile.Method == "" {
		profile.Method = "auth/psw"
	}
	if profile.ID == "" || profile.Name == "" {
		return errors.New("请填写接入点名称")
	}
	if !strings.Contains(profile.Gateway, "://") {
		profile.Gateway = "https://" + profile.Gateway
	}
	gateway, err := url.Parse(profile.Gateway)
	if err != nil || gateway.Scheme != "https" || gateway.Hostname() == "" || gateway.User != nil || (gateway.Path != "" && gateway.Path != "/") || gateway.RawQuery != "" || gateway.Fragment != "" {
		return errors.New("请输入 HTTPS 网关地址，地址只包含主机和可选端口")
	}
	profile.Gateway = "https://" + gateway.Host
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return net.ErrClosed
	}
	next := s.config
	next.Profiles = slices.Clone(next.Profiles)
	index := s.profileIndex(profile.ID)
	if index < 0 {
		profile.Disabled = nil
		next.Profiles = append(next.Profiles, profile)
	} else {
		previous := next.Profiles[index]
		if current := s.connections[profile.ID]; current != nil && current.status != Offline {
			return errors.New("断开接入点后再编辑")
		}
		profile.Disabled = previous.Disabled
		if previous.Gateway != profile.Gateway || previous.Method != profile.Method || previous.Username != profile.Username || previous.Domain != profile.Domain || previous.Phone != profile.Phone || (previous.Remember && !profile.Remember) {
			if err := s.forgetLocked(profile.ID); err != nil {
				return err
			}
			delete(s.connections, profile.ID)
		}
		next.Profiles[index] = profile
	}
	return s.commitLocked(next)
}

func (s *Service) DeleteProfile(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return net.ErrClosed
	}
	index := s.profileIndex(id)
	if index < 0 {
		return nil
	}
	if current := s.connections[id]; current != nil && current.status != Offline {
		return errors.New("断开接入点后再删除")
	}
	if err := s.forgetLocked(id); err != nil {
		return err
	}
	next := s.config
	next.Profiles = slices.Delete(slices.Clone(next.Profiles), index, index+1)
	next.Choices = slices.DeleteFunc(slices.Clone(next.Choices), func(choice store.Choice) bool { return choice.ProfileID == id })
	if err := s.commitLocked(next); err != nil {
		return err
	}
	delete(s.connections, id)
	return nil
}

func (s *Service) SetEnabled(id, appID string, enabled bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	index := s.profileIndex(id)
	if index < 0 {
		return errors.New("接入点已删除")
	}
	next := s.config
	next.Profiles = slices.Clone(next.Profiles)
	disabled := maps.Clone(next.Profiles[index].Disabled)
	if enabled {
		delete(disabled, appID)
	} else {
		if disabled == nil {
			disabled = make(map[string]bool)
		}
		disabled[appID] = true
	}
	next.Profiles[index].Disabled = disabled
	return s.commitLocked(next)
}

func (s *Service) Choose(target routing.Target, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conflict == nil || s.conflict.Target != target || !slices.Contains(s.conflict.Candidates, id) {
		return errors.New("目标的候选接入点已变化，请重试访问")
	}
	next := s.config
	next.Choices = slices.DeleteFunc(slices.Clone(next.Choices), func(choice store.Choice) bool { return choice.Target == target })
	next.Choices = append(next.Choices, store.Choice{Target: target, ProfileID: id})
	return s.commitLocked(next)
}

func (s *Service) commitLocked(next store.Config) error {
	if s.closed {
		return net.ErrClosed
	}
	if err := store.Save(s.path, next); err != nil {
		return fmt.Errorf("保存配置失败：%w", err)
	}
	s.config = next
	s.rebuildLocked()
	return nil
}

func (s *Service) rebuildLocked() {
	profiles := make([]routing.Profile, 0, len(s.config.Profiles))
	for _, profile := range s.config.Profiles {
		if current := s.connections[profile.ID]; current != nil {
			profiles = append(profiles, routing.Profile{ID: profile.ID, Online: current.status == Online, Resources: current.resources, Disabled: profile.Disabled})
		}
	}
	choices := make(map[routing.Target]string, len(s.config.Choices))
	for _, choice := range s.config.Choices {
		choices[choice.Target] = choice.ProfileID
	}
	s.routes = routing.NewSnapshot(profiles, choices)
	if s.conflict != nil {
		var conflict *routing.Conflict
		_, err := s.routes.Select(s.conflict.Target)
		if errors.As(err, &conflict) {
			s.conflict = conflict
		} else {
			s.conflict = nil
		}
	}
	for flow := range s.flows {
		id, err := s.routes.Select(flow.target)
		if err != nil || id != flow.profileID {
			delete(s.flows, flow)
			_ = flow.Conn.Close()
		}
	}
	s.signalLocked()
}
