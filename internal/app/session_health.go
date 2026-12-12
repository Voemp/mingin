package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"nelan/internal/atrust"
	"nelan/internal/store"
)

type sessionHealth interface {
	CheckSession(context.Context) error
}

func (s *Service) monitorSession(ctx context.Context, profile store.Profile, current *connection, session sessionHealth) {
	interval := s.healthCheckInterval()
	timer := time.NewTimer(interval)
	defer timer.Stop()
	for {
		wake := s.settingsWakeChan()
		select {
		case <-ctx.Done():
			return
		case <-wake:
			nextInterval := s.healthCheckInterval()
			if nextInterval != interval {
				interval = nextInterval
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
				timer.Reset(interval)
			}
			continue
		case <-timer.C:
		}
		check, cancel := context.WithTimeout(ctx, 20*time.Second)
		err := session.CheckSession(check)
		cancel()
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, atrust.ErrSessionExpired) || errors.Is(err, atrust.ErrSessionRotated) {
			s.replaceSession(profile, current, errors.Is(err, atrust.ErrSessionRotated))
			return
		}
		if err != nil {
			s.logs.Addf(LogWarn, "接入点「%s」健康检查失败：%v", profile.Name, err)
		}
		interval = s.healthCheckInterval()
		timer.Reset(interval)
	}
}

func (s *Service) replaceSession(profile store.Profile, current *connection, rotated bool) {
	s.mu.Lock()
	if s.closed || s.connections[profile.ID] != current {
		s.mu.Unlock()
		return
	}
	if idx := s.profileIndex(profile.ID); idx >= 0 {
		profile = s.config.Profiles[idx]
	}
	if current.cancel != nil {
		current.cancel()
	}
	oldSession := current.session
	autoReconnect := s.config.Settings.IsAutoReconnect()
	savedPassphrase := current.passphrase
	if savedPassphrase == "" && profile.Remember && s.secrets != nil {
		if val, err := s.secrets.Get(profile.ID + ".password"); err == nil {
			savedPassphrase = string(val)
		}
	}
	if rotated {
		s.logs.Addf(LogInfo, "接入点「%s」会话已续期轮换", profile.Name)
	} else {
		s.logs.Addf(LogWarn, "接入点「%s」会话已过期", profile.Name)
	}

	if !autoReconnect {
		next := &connection{
			status:     Offline,
			problem:    "连接已断开（自动重连已关闭）",
			resources:  current.resources,
			passphrase: current.passphrase,
		}
		if !rotated && profile.Remember && s.secrets != nil {
			_ = s.secrets.Delete(profile.ID + ".session")
		}
		s.connections[profile.ID] = next
		s.rebuildLocked()
		s.mu.Unlock()
		if oldSession != nil {
			_ = oldSession.Close()
		}
		s.logs.Addf(LogWarn, "接入点「%s」连接已断开（自动重连已关闭）", profile.Name)
		s.notify(NotifyEvent{
			ProfileID:   profile.ID,
			ProfileName: profile.Name,
			Title:       "nelan 连接已断开",
			Body:        fmt.Sprintf("接入点「%s」连接已断开（自动重连已关闭）。", profile.Name),
			NeedsAuth:   false,
		})
		return
	}

	if rotated && len(current.resume) != 0 {
		renewCtx, renewCancel := context.WithCancel(context.Background())
		renewConn := &connection{
			status:     Connecting,
			problem:    "正在续期",
			resources:  current.resources,
			passphrase: savedPassphrase,
			resume:     current.resume,
			cancel:     renewCancel,
		}
		s.connections[profile.ID] = renewConn
		s.rebuildLocked()
		s.mu.Unlock()
		if oldSession != nil {
			_ = oldSession.Close()
			oldSession = nil
		}
		s.logs.Addf(LogInfo, "接入点「%s」正在自动续期会话", profile.Name)
		if ok, _ := s.attemptLogin(renewCtx, profile, renewConn, false, true, true); ok {
			return
		}
		s.mu.Lock()
		aborted := s.closed || s.connections[profile.ID] != renewConn || renewCtx.Err() != nil
		renewCancel()
		if aborted {
			s.mu.Unlock()
			return
		}
		if profile.Remember && s.secrets != nil {
			_ = s.secrets.Delete(profile.ID + ".session")
		}
		s.logs.Addf(LogWarn, "接入点「%s」会话续期失败，尝试自动重新登录", profile.Name)
	}

	if !rotated && profile.Remember && s.secrets != nil {
		_ = s.secrets.Delete(profile.ID + ".session")
	}

	method := profile.Method
	if method == "" {
		method = "auth/psw"
	}
	if method == "auth/psw" && savedPassphrase == "" {
		next := &connection{
			status:    Offline,
			problem:   "连接已断开，未保存密码，需要手动重新登录",
			resources: current.resources,
		}
		s.connections[profile.ID] = next
		s.rebuildLocked()
		s.mu.Unlock()
		if oldSession != nil {
			_ = oldSession.Close()
		}
		s.logs.Addf(LogWarn, "接入点「%s」无法自动重连：未保存密码，需要手动重新登录", profile.Name)
		s.notify(NotifyEvent{
			ProfileID:   profile.ID,
			ProfileName: profile.Name,
			Title:       "nelan 需要重新登录",
			Body:        fmt.Sprintf("接入点「%s」连接已断开，需要手动重新登录。", profile.Name),
			NeedsAuth:   true,
		})
		return
	}

	reloginCtx, reloginCancel := context.WithCancel(context.Background())
	reloginConn := &connection{
		status:     Connecting,
		problem:    "正在自动重连",
		resources:  current.resources,
		passphrase: savedPassphrase,
		cancel:     reloginCancel,
	}
	s.connections[profile.ID] = reloginConn
	s.rebuildLocked()
	s.mu.Unlock()
	if oldSession != nil {
		_ = oldSession.Close()
	}
	s.logs.Addf(LogInfo, "接入点「%s」正在自动重新登录", profile.Name)
	ok, asked := s.attemptLogin(reloginCtx, profile, reloginConn, true, false, true)
	if ok {
		return
	}
	s.mu.Lock()
	active := !s.closed && s.connections[profile.ID] == reloginConn && reloginCtx.Err() == nil
	if active && reloginConn.problem == "" {
		reloginConn.problem = "连接已断开，需要手动重新登录"
		s.signalLocked()
	}
	s.mu.Unlock()
	if active && !asked {
		s.logs.Addf(LogWarn, "接入点「%s」自动重连失败，需要手动重新登录", profile.Name)
		s.notify(NotifyEvent{
			ProfileID:   profile.ID,
			ProfileName: profile.Name,
			Title:       "nelan 需要重新登录",
			Body:        fmt.Sprintf("接入点「%s」连接已断开，需要手动重新登录。", profile.Name),
			NeedsAuth:   true,
		})
	}
}
