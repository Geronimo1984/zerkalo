// Package store — настройки зеркал и их состояние.
//
// config.json пишет только окно программы; state/<id>.json пишет фоновый прогон.
// Так окно и фоновое копирование не затирают изменения друг друга.
package store

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Mirror — настройка одного зеркала.
type Mirror struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Src         string   `json:"src"`
	Dst         string   `json:"dst"`
	IntervalMin int      `json:"intervalMin"` // как часто копировать, минут
	KeepDays    int      `json:"keepDays"`    // сколько дней хранить версии
	AlertDays   int      `json:"alertDays"`   // уведомить, если копии нет дольше
	Excludes    []string `json:"excludes"`
	Enabled     bool     `json:"enabled"`
}

// State — что известно о последних прогонах зеркала.
type State struct {
	LastOK      time.Time `json:"lastOk"`
	LastRun     time.Time `json:"lastRun"`
	LastResult  string    `json:"lastResult"`
	LastError   string    `json:"lastError"`
	LastAlert   time.Time `json:"lastAlert"`
	Unavailable bool      `json:"unavailable"` // при последней попытке диск не был подключён
}

// Config — все настройки программы.
type Config struct {
	Mirrors []Mirror `json:"mirrors"`
	Music   bool     `json:"music"`
}

var mu sync.Mutex

// Dir — папка данных: ~/Library/Application Support/ZERKALO или %APPDATA%\ZERKALO.
func Dir() string {
	base, err := os.UserConfigDir()
	if err != nil {
		base = os.TempDir()
	}
	d := filepath.Join(base, "ZERKALO")
	os.MkdirAll(filepath.Join(d, "state"), 0o755)
	return d
}

// Load читает настройки; при первом запуске музыка включена.
func Load() Config {
	mu.Lock()
	defer mu.Unlock()
	c := Config{Music: true}
	if b, err := os.ReadFile(filepath.Join(Dir(), "config.json")); err == nil {
		json.Unmarshal(b, &c)
	}
	return c
}

// Save пишет настройки атомарно (временный файл + переименование).
func Save(c Config) error {
	mu.Lock()
	defer mu.Unlock()
	return writeJSON(filepath.Join(Dir(), "config.json"), c)
}

// Find — зеркало по ID.
func (c Config) Find(id string) (Mirror, bool) {
	for _, m := range c.Mirrors {
		if m.ID == id {
			return m, true
		}
	}
	return Mirror{}, false
}

// LoadState читает состояние зеркала.
func LoadState(id string) State {
	var s State
	if b, err := os.ReadFile(statePath(id)); err == nil {
		json.Unmarshal(b, &s)
	}
	return s
}

// SaveState пишет состояние зеркала.
func SaveState(id string, s State) error { return writeJSON(statePath(id), s) }

// DeleteState удаляет состояние удалённого зеркала.
func DeleteState(id string) { os.Remove(statePath(id)) }

func statePath(id string) string { return filepath.Join(Dir(), "state", id+".json") }

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// NewID — короткий случайный идентификатор зеркала (латиница: идёт в имена заданий планировщика).
func NewID() string {
	b := make([]byte, 4)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// Log дописывает строку в журнал; журнал больше 1 МБ укорачивается до последней половины.
func Log(format string, args ...any) {
	mu.Lock()
	defer mu.Unlock()
	p := LogPath()
	if st, err := os.Stat(p); err == nil && st.Size() > 1<<20 {
		if b, err := os.ReadFile(p); err == nil {
			b = b[len(b)/2:]
			if i := strings.IndexByte(string(b), '\n'); i >= 0 {
				b = b[i+1:]
			}
			os.WriteFile(p, b, 0o644)
		}
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s %s\n", time.Now().Format("2006-01-02 15:04:05"), fmt.Sprintf(format, args...))
}

// LogPath — путь к журналу.
func LogPath() string { return filepath.Join(Dir(), "zerkalo.log") }

// ReadLog — последние n строк журнала.
func ReadLog(n int) []string {
	b, err := os.ReadFile(LogPath())
	if err != nil {
		return nil
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines
}
