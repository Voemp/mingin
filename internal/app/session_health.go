package app

import (
	"context"
	"errors"
	"time"

	"mingin/internal/atrust"
	"mingin/internal/store"
)

type sessionHealth interface {
	CheckSession(context.Context) error
}

func (s *Service) monitorSession(ctx context.Context, profile store.Profile, current *connection, session sessionHealth) {
	ticker := time.NewTicker(2 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		check, cancel := context.WithTimeout(ctx, 20*time.Second)
		err := session.CheckSession(check)
		cancel()
		if errors.Is(err, atrust.ErrSessionExpired) || errors.Is(err, atrust.ErrSessionRotated) {
			s.replaceSession(profile, current, errors.Is(err, atrust.ErrSessionRotated))
			return
		}
	}
}

func (s *Service) replaceSession(profile store.Profile, current *connection, rotated bool) {
	s.mu.Lock()
	if s.closed || s.connections[profile.ID] != current {
		s.mu.Unlock()
		return
	}
	current.cancel()
	next := &connection{status: Offline, problem: "会话已过期，请重新登录", resources: current.resources, passphrase: current.passphrase}
	s.connections[profile.ID] = next
	var renew func()
	if rotated && len(current.resume) != 0 {
		ctx, cancel := context.WithCancel(context.Background())
		next.status, next.problem = Connecting, "正在续期"
		next.resume, next.cancel = current.resume, cancel
		renew = func() { s.login(ctx, profile, next, false, true) }
	} else if profile.Remember && s.secrets != nil {
		_ = s.secrets.Delete(profile.ID + ".session")
	}
	s.rebuildLocked()
	s.mu.Unlock()
	_ = current.session.Close()
	if renew != nil {
		renew()
	}
}
