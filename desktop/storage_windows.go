package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"unsafe"

	"github.com/yin-hen/clash-speedtest-desktop/internal/app"
	"github.com/yin-hen/clash-speedtest-desktop/speedtester"
	"golang.org/x/sys/windows"
	_ "modernc.org/sqlite"
)

// Store preferences and history separately. DPAPI binds data to this Windows
// user. Never fall back to a plaintext database on encryption failure.
func protect(data []byte, encrypt bool) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("空的配置数据")
	}
	in := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	var out windows.DataBlob
	var err error
	if encrypt {
		err = windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	if err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return append([]byte(nil), unsafe.Slice(out.Data, int(out.Size))...), nil
}

type History struct {
	ID      string
	Time    int64
	Mode    string
	Sites   []speedtester.SiteTarget
	Results []app.ResultDTO
}

func openDB(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`PRAGMA busy_timeout=3000;
 CREATE TABLE IF NOT EXISTS settings(id INTEGER PRIMARY KEY, data BLOB NOT NULL);
 CREATE TABLE IF NOT EXISTS history(id TEXT PRIMARY KEY, stamp INTEGER NOT NULL, mode TEXT, count INTEGER, data BLOB NOT NULL);`)
	if err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func (d *Desktop) Preferences() (string, error) {
	var b []byte
	err := d.db.QueryRow("SELECT data FROM settings WHERE id=1").Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return "{}", nil
	}
	if err != nil {
		return "", err
	}
	data, err := protect(b, false)
	return string(data), err
}
func (d *Desktop) SavePreferences(value string) error {
	if len(value) > 1024*1024 || !json.Valid([]byte(value)) {
		return errors.New("配置无效或过大")
	}
	b, err := protect([]byte(value), true)
	if err != nil {
		return err
	}
	_, err = d.db.Exec("INSERT OR REPLACE INTO settings VALUES(1,?)", b)
	return err
}

func (d *Desktop) Remember(h History) error {
	if h.ID == "" || len(h.Results) == 0 {
		return errors.New("没有可保存的结果")
	}
	for i := range h.Results {
		h.Results[i].ProxyConfig = nil
	}
	data, err := json.Marshal(h)
	if err != nil {
		return err
	}
	b, err := protect(data, true)
	if err != nil {
		return err
	}
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec("INSERT OR REPLACE INTO history VALUES(?,?,?,?,?)", h.ID, h.Time, h.Mode, len(h.Results), b); err != nil {
		return err
	}
	if _, err = tx.Exec("DELETE FROM history WHERE id NOT IN (SELECT id FROM history ORDER BY stamp DESC LIMIT 50)"); err != nil {
		return err
	}
	return tx.Commit()
}

type Entry struct {
	ID    string
	Time  int64
	Mode  string
	Count int
}

func (d *Desktop) ListHistory() ([]Entry, error) {
	rows, err := d.db.Query("SELECT id,stamp,mode,count FROM history ORDER BY stamp DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	entries := []Entry{}
	for rows.Next() {
		var e Entry
		if err := rows.Scan(&e.ID, &e.Time, &e.Mode, &e.Count); err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	return entries, rows.Err()
}

func (d *Desktop) Recall(id string) (History, error) {
	var h History
	var data []byte
	if err := d.db.QueryRow("SELECT data FROM history WHERE id=?", id).Scan(&data); err != nil {
		return h, err
	}
	raw, err := protect(data, false)
	if err != nil {
		return h, err
	}
	err = json.Unmarshal(raw, &h)
	return h, err
}

func (d *Desktop) Forget(id string) error {
	_, err := d.db.Exec("DELETE FROM history WHERE id=?", id)
	return err
}
