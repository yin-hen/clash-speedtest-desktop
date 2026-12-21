package app

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestRosterAndCancellation(t *testing.T) {
	const yaml = "proxies:\n  - {name: Z, type: socks5, server: 127.0.0.1, port: 1, password: private-value}\n  - {name: A, type: socks5, server: 127.0.0.1, port: 2}"
	var s Session
	req := CreateJobRequest{ConfigInput: yaml, Mode: "fast"}
	var events []Event
	report, err := s.Run(context.Background(), "id", req, false, func(e Event) {
		events = append(events, e)
		s.Stop("stale")
		if _, _, err := s.begin(context.Background(), "next"); err == nil {
			t.Error("concurrent job accepted")
		}
		s.Stop("id")
	})
	if err != nil || !report.Cancelled || len(events) != 1 || len(events[0].Nodes) != 2 || events[0].Nodes[0].Name != "A" {
		t.Fatalf("%v %+v %v", err, report, events)
	}
	data, _ := json.Marshal(events)
	if strings.Contains(string(data), "private-value") {
		t.Error("credentials in events")
	}
	req.ConfigInput = "other"
	if _, err := s.Inspect(context.Background(), "second", PreviewRequest{ConfigInput: yaml}); err != nil {
		t.Fatal(err)
	}
}
