package app

import (
	"context"
	"errors"
	"maps"
	"net"
	"slices"

	"mingin/internal/atrust"
	"mingin/internal/routing"
	"mingin/internal/store"
)

func (s *Service) Connect(id, passphrase string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	index := s.profileIndex(id)
	if s.closed || index < 0 {
		return errors.New("接入点已删除或客户端已关闭")
	}
	previous := s.connections[id]
	if previous != nil && previous.status != Offline {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	current := &connection{cancel: cancel, status: Connecting, passphrase: passphrase}
	if previous != nil {
		current.resources = previous.resources
		current.resume = previous.resume
		if passphrase == "" {
			current.passphrase = previous.passphrase
		}
	}
	if passphrase != "" {
		current.resume = nil
	}
	s.connections[id] = current
	s.rebuildLocked()
	profile := s.config.Profiles[index]
	s.workers.Go(func() { s.login(ctx, profile, current, passphrase != "", false) })
	return nil
}

func (s *Service) login(ctx context.Context, profile store.Profile, current *connection, fresh, renewing bool) {
	// A profile's immutable login settings are captured before starting this worker.
	s.mu.Lock()
	if s.connections[profile.ID] != current {
		s.mu.Unlock()
		return
	}
	passphrase, resume := current.passphrase, current.resume
	if profile.Remember && s.secrets != nil && !renewing {
		if passphrase == "" {
			value, _ := s.secrets.Get(profile.ID + ".password")
			passphrase = string(value)
		}
		if !fresh && len(resume) == 0 {
			resume, _ = s.secrets.Get(profile.ID + ".session")
		}
	}
	s.mu.Unlock()
	settings := atrust.Settings{
		Gateway: profile.Gateway, Method: profile.Method, Username: profile.Username,
		Password: passphrase, Domain: profile.Domain, Phone: profile.Phone, Resume: resume,
	}
	if renewing {
		settings.Password = ""
		settings.ResumeOnly = true
	}
	settings.Save = func(value []byte) error {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.connections[profile.ID] == current && ctx.Err() == nil {
			current.resume = slices.Clone(value)
			if profile.Remember && s.secrets != nil && s.secrets.Set(profile.ID+".session", value) != nil {
				current.problem = "系统凭据库不可用，会话仅保留在本次运行中"
				s.signalLocked()
			}
		}
		return nil
	}
	session, err := s.connect(ctx, settings, func(ctx context.Context, challenge atrust.Challenge) (atrust.Answer, error) {
		if renewing {
			return atrust.Answer{}, errors.New("需要重新登录")
		}
		return s.ask(ctx, profile.ID, current, challenge)
	})
	s.mu.Lock()
	if s.connections[profile.ID] != current || ctx.Err() != nil {
		s.mu.Unlock()
		if session != nil {
			_ = session.Close()
		}
		return
	}
	defer s.mu.Unlock()
	current.prompt, current.answer = nil, nil
	if err != nil {
		current.status, current.problem = Offline, err.Error()
		if renewing {
			current.problem = "会话续期失败，请重新登录"
		}
		current.passphrase = ""
		current.resume = nil
		current.cancel()
	} else {
		current.session = session
		current.resources = slices.Clone(session.Resources())
		current.status = Online
		if profile.Remember {
			current.passphrase = passphrase
			if passphrase != "" && s.secrets != nil && s.secrets.Set(profile.ID+".password", []byte(passphrase)) != nil {
				current.problem = "系统凭据库不可用，凭据仅保留在本次运行中"
			}
		} else {
			current.passphrase = ""
		}
		if health, ok := session.(sessionHealth); ok {
			s.workers.Go(func() { s.monitorSession(ctx, profile, current, health) })
		}
	}
	s.rebuildLocked()
}

func (s *Service) ask(ctx context.Context, id string, current *connection, challenge atrust.Challenge) (atrust.Answer, error) {
	s.mu.Lock()
	if s.connections[id] != current || ctx.Err() != nil {
		s.mu.Unlock()
		return atrust.Answer{}, context.Canceled
	}
	s.nextPrompt++
	prompt := &Prompt{ID: s.nextPrompt, Challenge: challenge}
	answer := make(chan atrust.Answer, 1)
	current.prompt, current.answer = prompt, answer
	s.signalLocked()
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if current.prompt == prompt {
			current.prompt, current.answer = nil, nil
			s.signalLocked()
		}
	}()
	select {
	case response := <-answer:
		return response, nil
	case <-ctx.Done():
		return atrust.Answer{}, ctx.Err()
	}
}

func (s *Service) Answer(id string, promptID uint64, answer atrust.Answer) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if current := s.connections[id]; current != nil && current.prompt != nil && current.prompt.ID == promptID {
		select {
		case current.answer <- answer:
		default:
		}
	}
}

func (s *Service) Disconnect(id string, forget bool) error {
	s.mu.Lock()
	current := s.connections[id]
	var err error
	if forget {
		err = s.forgetLocked(id)
	}
	if current == nil {
		s.mu.Unlock()
		return err
	}
	if current.cancel != nil {
		current.cancel()
	}
	previous := &connection{status: Offline, resources: current.resources}
	index := s.profileIndex(id)
	if !forget && index >= 0 && s.config.Profiles[index].Remember {
		previous.resume, previous.passphrase = current.resume, current.passphrase
	}
	s.connections[id] = previous
	s.rebuildLocked()
	s.mu.Unlock()
	if current.session != nil {
		return errors.Join(err, current.session.Close())
	}
	return err
}

func (s *Service) forgetLocked(id string) error {
	if current := s.connections[id]; current != nil {
		current.resume, current.passphrase = nil, ""
	}
	index := s.profileIndex(id)
	if s.secrets == nil || index < 0 || !s.config.Profiles[index].Remember {
		return nil
	}
	if err := errors.Join(s.secrets.Delete(id+".password"), s.secrets.Delete(id+".session")); err != nil {
		return errors.New("系统凭据库未能清除已保存的登录信息")
	}
	return nil
}

func (s *Service) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	var sessions []Session
	for _, current := range s.connections {
		if current.cancel != nil {
			current.cancel()
		}
		if current.session != nil {
			sessions = append(sessions, current.session)
		}
	}
	for conn := range s.flows {
		_ = conn.Conn.Close()
	}
	clear(s.flows)
	clear(s.connections)
	s.mu.Unlock()
	for _, session := range sessions {
		_ = session.Close()
	}
	s.workers.Wait()
}

func (s *Service) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	target, err := routing.ParseTarget(network, address)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, net.ErrClosed
	}
	id, err := s.routes.Select(target)
	if err != nil {
		var conflict *routing.Conflict
		if errors.As(err, &conflict) {
			s.conflict = conflict
			s.signalLocked()
		}
		s.mu.Unlock()
		return nil, err
	}
	current := s.connections[id]
	disabled := s.config.Profiles[s.profileIndex(id)].Disabled
	s.mu.Unlock()
	conn, err := current.session.DialContext(atrust.WithDisabledApps(ctx, disabled), target.Network, target.Address())
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	newID, err := s.routes.Select(target)
	if s.closed || err != nil || newID != id || s.connections[id] != current || !maps.Equal(disabled, s.config.Profiles[s.profileIndex(id)].Disabled) {
		_ = conn.Close()
		return nil, errors.New("拨号期间目标路由已变更")
	}
	tracked := &flow{Conn: conn, service: s, target: target, profileID: id}
	s.flows[tracked] = struct{}{}
	return tracked, nil
}

type flow struct {
	net.Conn
	service   *Service
	target    routing.Target
	profileID string
}

func (f *flow) Close() error {
	f.service.mu.Lock()
	delete(f.service.flows, f)
	f.service.mu.Unlock()
	return f.Conn.Close()
}

func (f *flow) CloseWrite() error {
	if conn, ok := f.Conn.(interface{ CloseWrite() error }); ok {
		return conn.CloseWrite()
	}
	return f.Close()
}
