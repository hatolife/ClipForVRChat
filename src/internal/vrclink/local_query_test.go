package vrclink

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestStreamRecoveryRequiresIdleLocalVRChat(t *testing.T) {
	for _, stage := range []string{"ready", "playing", "visible", "stopped", "wrong port", "missing reply", "different full path", "redirect", "cancelled"} {
		t.Run(stage, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				path := r.URL.Path
				switch path {
				case "/":
					fmt.Fprintf(w, `{"NAME":%q,"OSC_IP":"127.0.0.1","OSC_PORT":9000,"OSC_TRANSPORT":"UDP"}`, testQueryName)
					return
				case "/usercamera/Streaming", "/usercamera/DollyPathsStayVisible":
				case "/dolly/Play":
					if stage == "redirect" {
						http.Redirect(w, r, "/usercamera/DollyPathsStayVisible", http.StatusFound)
						return
					}
					if stage == "missing reply" {
						fmt.Fprint(w, `{"FULL_PATH":"/dolly/Play","ACCESS":3,"TYPE":"T","VALUE":[null]}`)
						return
					}
					if stage == "different full path" {
						path = "/dolly/Other"
					}
				default:
					t.Errorf("unexpected path %s", path)
				}
				value := path == "/usercamera/Streaming" && stage != "stopped" || path == "/usercamera/DollyPathsStayVisible" && stage == "visible" || path == "/dolly/Play" && stage == "playing"
				fmt.Fprintf(w, `{"FULL_PATH":%q,"ACCESS":3,"TYPE":"T","VALUE":[%t]}`, path, value)
			}))
			defer s.Close()
			target := avatarQueryTarget{name: testQueryName, port: s.Listener.Addr().(*net.TCPAddr).Port, oscPort: 9000}
			if stage == "wrong port" {
				target.oscPort++
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if stage == "cancelled" {
				cancel()
			}
			if target.streamDollyIdle(ctx) != (stage == "ready") {
				t.Fatalf("unexpected recovery decision for %s", stage)
			}
		})
	}
}
