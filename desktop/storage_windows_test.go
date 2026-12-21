package main

import (
	"bytes"
	"github.com/yin-hen/clash-speedtest-desktop/internal/app"
	"path/filepath"
	"testing"
)

func TestEncryptedStorage(t *testing.T) {
	db, err := openDB(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	d := Desktop{db: db}
	pref := `{"configInput":"fake-private-subscription"}`
	if err := d.SavePreferences(pref); err != nil {
		t.Fatal(err)
	}
	var raw []byte
	if err := db.QueryRow("SELECT data FROM settings").Scan(&raw); err != nil || bytes.Contains(raw, []byte("fake-private")) {
		t.Fatal("settings unprotected", err)
	}
	if got, err := d.Preferences(); err != nil || got != pref {
		t.Fatal(got, err)
	}
	if err := d.Remember(History{ID: "demo", Results: []app.ResultDTO{{ProxyName: "Tokyo", ProxyConfig: map[string]any{"password": "discard"}}}}); err != nil {
		t.Fatal(err)
	}
	if h, err := d.Recall("demo"); err != nil || len(h.Results) != 1 || h.Results[0].ProxyConfig != nil || h.Results[0].ProxyName != "Tokyo" {
		t.Fatal(err, h)
	}
	if err := d.Forget("demo"); err != nil {
		t.Fatal(err)
	}
	if l, err := d.ListHistory(); err != nil || len(l) != 0 {
		t.Fatal(err, l)
	}
}
