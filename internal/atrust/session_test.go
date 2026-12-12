package atrust

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/mythologyli/zju-connect/client/atrust/auth"
	"github.com/mythologyli/zju-connect/client/authchallenge"

	"nelan/internal/routing"
)

func TestParseAndApplyAppNames(t *testing.T) {
	raw := []byte(`{
		"code": 0,
		"data": {
			"appList": {
				"data": {
					"appInfo": [
						{
							"apps": [
								{"id": "app-1", "name": "教务管理系统"},
								{"id": "app-2", "appName": "内网 GitLab"},
								{"id": "app-3", "title": "财务报销平台"},
								{"id": "app-4", "displayName": "图书馆数据库"}
							]
						}
					]
				}
			}
		}
	}`)
	names := parseAppNames(raw)
	resources := []resource{
		{Resource: routing.Resource{AppID: "app-1", Domain: "jw.example.edu"}},
		{Resource: routing.Resource{AppID: "app-2"}},
		{Resource: routing.Resource{AppID: "app-3"}},
		{Resource: routing.Resource{AppID: "app-4"}},
		{Resource: routing.Resource{AppID: "app-unknown"}},
	}
	applyAppNames(resources, names)
	want := []string{"教务管理系统", "内网 GitLab", "财务报销平台", "图书馆数据库", ""}
	for i, w := range want {
		if resources[i].AppName != w {
			t.Fatalf("resources[%d].AppName = %q, want %q", i, resources[i].AppName, w)
		}
	}
}

func TestFetchAppNamesFromGateway(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/passport/v1/public/authConfig":
			_, _ = io.WriteString(w, `{"code":0,"data":{"isLogin":1,"csrfToken":"tok-1"}}`)
		case "/controller/v1/user/clientResource":
			if r.Header.Get("x-csrf-token") != "tok-1" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			_, _ = io.WriteString(w, `{"code":0,"data":{"appList":{"data":{"appInfo":[{"apps":[{"id":"app-1","name":"科研平台"}]}]}}}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	gateway := strings.TrimPrefix(server.URL, "https://")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	names := fetchAppNames(ctx, gateway, (&net.Dialer{}).DialContext, "sid-1", auth.ClientAuthData{DeviceID: "dev-1"})
	if names["app-1"] != "科研平台" {
		t.Fatalf("got names = %+v, want 科研平台", names)
	}

	// Non-fatal on failure
	failing := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer failing.Close()
	if got := fetchAppNames(ctx, strings.TrimPrefix(failing.URL, "https://"), (&net.Dialer{}).DialContext, "sid-1", auth.ClientAuthData{}); len(got) != 0 {
		t.Fatalf("expected empty map on failure, got %+v", got)
	}
}

func TestChallengeHandlerPreservesCodeKindAndDeviceMessage(t *testing.T) {
	gateway, _ := url.Parse("https://vpn.example.org")
	var captured []Challenge
	handler := challengeHandler(context.Background(), gateway, func(_ context.Context, c Challenge) (Answer, error) {
		captured = append(captured, c)
		return Answer{Text: "1"}, nil
	})

	for _, tc := range []struct {
		kind     authchallenge.CodeKind
		msg      string
		wantKind string
		wantSub  string
	}{
		{authchallenge.CodeSMS, "Please enter SMS", "sms", "短信"},
		{authchallenge.CodeTOTP, "", "totp", "TOTP"},
		{authchallenge.CodeRadius, "", "radius", "RADIUS"},
		{authchallenge.CodeDevice, "1) Laptop os=Windows\nTrusted devices: 2/2, enter 1 number(s) to unbind", "device", "1) Laptop os=Windows"},
	} {
		if _, err := handler.HandleCodeChallenge(authchallenge.CodeChallenge{Kind: tc.kind, Message: tc.msg}); err != nil {
			t.Fatal(err)
		}
		last := captured[len(captured)-1]
		if last.Kind != "code" || last.CodeKind != tc.wantKind || !strings.Contains(last.Message, tc.wantSub) {
			t.Fatalf("challenge = %+v, want kind=%q sub=%q", last, tc.wantKind, tc.wantSub)
		}
	}
}
