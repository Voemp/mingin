package app

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"testing"

	"mingin/internal/atrust"
	"mingin/internal/routing"
	"mingin/internal/store"
)

type healthTestSession struct {
	closed bool
}

func (*healthTestSession) Resources() []routing.Resource { return nil }
func (*healthTestSession) DialContext(context.Context, string, string) (net.Conn, error) {
	return nil, errors.New("test connection")
}
func (s *healthTestSession) Close() error { s.closed = true; return nil }

func TestRotateSessionKeepsOtherGatewayConnected(t *testing.T) {
	old, refreshed, other := &healthTestSession{}, &healthTestSession{}, &healthTestSession{}
	connector := func(_ context.Context, settings atrust.Settings, _ func(context.Context, atrust.Challenge) (atrust.Answer, error)) (Session, error) {
		if !old.closed || !settings.ResumeOnly || string(settings.Resume) != "rotated" {
			return nil, errors.New("旧会话仍在线或未使用续期凭据")
		}
		return refreshed, nil
	}
	service, err := Open(filepath.Join(t.TempDir(), "profiles.json"), nil, connector)
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	profile := store.Profile{ID: "a", Name: "A", Gateway: "https://a.test"}
	if err := service.SaveProfile(profile); err != nil {
		t.Fatal(err)
	}
	if err := service.SaveProfile(store.Profile{ID: "b", Name: "B", Gateway: "https://b.test"}); err != nil {
		t.Fatal(err)
	}
	_, cancel := context.WithCancel(context.Background())
	current := &connection{status: Online, session: old, cancel: cancel, resume: []byte("rotated")}
	service.connections["a"] = current
	service.connections["b"] = &connection{status: Online, session: other}
	service.replaceSession(profile, current, true)
	state := service.State()
	if state.Profiles[0].Status != Online || state.Profiles[1].Status != Online || other.closed {
		t.Fatalf("续期后状态：%+v", state.Profiles)
	}
	if service.connections["a"].session != refreshed {
		t.Fatal("未换成续期后的会话")
	}
}
