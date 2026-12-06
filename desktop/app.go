package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"zerkalo/internal/mirror"
	"zerkalo/internal/runner"
	"zerkalo/internal/schedule"
	"zerkalo/internal/store"
)

// App — мост между окном и движком.
type App struct {
	ctx     context.Context
	mu      sync.Mutex
	running map[string]context.CancelFunc
}

func newApp() *App { return &App{running: map[string]context.CancelFunc{}} }

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	setDockIcon(appIcon)
}

// MirrorView — зеркало с состоянием для окна.
type MirrorView struct {
	store.Mirror
	State     store.State `json:"state"`
	Connected bool        `json:"connected"`
	Scheduled bool        `json:"scheduled"`
	Running   bool        `json:"running"`
	Versions  int         `json:"versions"`
}

// Mirrors — список зеркал с состоянием.
func (a *App) Mirrors() []MirrorView {
	c := store.Load()
	out := make([]MirrorView, 0, len(c.Mirrors))
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, m := range c.Mirrors {
		connected := mirror.HasMarker(m.Dst)
		v := MirrorView{Mirror: m, State: store.LoadState(m.ID), Connected: connected,
			Scheduled: schedule.Installed(m.ID), Running: a.running[m.ID] != nil}
		if connected {
			v.Versions = len(mirror.Versions(m.Dst))
		}
		out = append(out, v)
	}
	return out
}

// NewMirror — заготовка нового зеркала с настройками по умолчанию.
func (a *App) NewMirror() store.Mirror {
	return store.Mirror{IntervalMin: 30, KeepDays: 7, AlertDays: 3, Enabled: true,
		Excludes: append([]string(nil), mirror.DefaultExcludes...)}
}

// ChooseFolder — системный выбор папки.
func (a *App) ChooseFolder(title string) (string, error) {
	return wruntime.OpenDirectoryDialog(a.ctx, wruntime.OpenDialogOptions{Title: title, CanCreateDirectories: true})
}

// SaveMirror проверяет и сохраняет зеркало, ставит метку в назначение и настраивает автозапуск.
func (a *App) SaveMirror(m store.Mirror) (store.Mirror, error) {
	m.Src = filepath.Clean(strings.TrimSpace(m.Src))
	m.Dst = filepath.Clean(strings.TrimSpace(m.Dst))
	if err := validate(m); err != nil {
		return m, err
	}
	if m.ID == "" {
		m.ID = store.NewID()
	}
	if strings.TrimSpace(m.Name) == "" {
		m.Name = filepath.Base(m.Src)
	}
	if m.IntervalMin < schedule.MinInterval {
		m.IntervalMin = schedule.MinInterval
	}
	if err := mirror.Init(m.Dst, m.ID); err != nil {
		if errors.Is(err, mirror.ErrForeignDst) {
			return m, errors.New("в папке назначения уже лежат другие файлы. Выберите пустую папку — ZERKALO удаляет из зеркала всё, чего нет в источнике")
		}
		return m, err
	}

	c := store.Load()
	replaced := false
	for i := range c.Mirrors {
		if c.Mirrors[i].ID == m.ID {
			c.Mirrors[i], replaced = m, true
		}
	}
	if !replaced {
		c.Mirrors = append(c.Mirrors, m)
	}
	if err := store.Save(c); err != nil {
		return m, err
	}
	if !m.Enabled {
		return m, schedule.Uninstall(m.ID)
	}
	exe, err := executable()
	if err != nil {
		return m, err
	}
	if err := schedule.Install(m.ID, m.IntervalMin, exe); err != nil {
		return m, errors.New("зеркало сохранено, но автозапуск не настроен: " + err.Error())
	}
	store.Log("[%s] настроено: %s → %s, каждые %d мин", m.Name, m.Src, m.Dst, m.IntervalMin)
	return m, nil
}

func validate(m store.Mirror) error {
	if m.Src == "." || m.Dst == "." {
		return errors.New("выберите обе папки: откуда и куда")
	}
	st, err := os.Stat(m.Src)
	if err != nil || !st.IsDir() {
		return errors.New("папка-источник не найдена")
	}
	if m.Src == m.Dst || inside(m.Dst, m.Src) {
		return errors.New("зеркало нельзя класть внутрь самого источника — оно будет копировать само себя")
	}
	if inside(m.Src, m.Dst) {
		return errors.New("источник не может лежать внутри папки зеркала")
	}
	return nil
}

func inside(child, parent string) bool {
	rel, err := filepath.Rel(parent, child)
	return err == nil && rel != "." && !strings.HasPrefix(rel, "..")
}

// executable — путь к программе для планировщика (символьные ссылки раскрыты).
func executable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	return exe, nil
}

// DeleteMirror убирает зеркало и его автозапуск. Файлы на диске не трогаются.
func (a *App) DeleteMirror(id string) error {
	a.Cancel(id)
	schedule.Uninstall(id)
	c := store.Load()
	kept := c.Mirrors[:0]
	for _, m := range c.Mirrors {
		if m.ID != id {
			kept = append(kept, m)
		} else {
			store.Log("[%s] зеркало удалено из списка (файлы на диске сохранены)", m.Name)
		}
	}
	c.Mirrors = kept
	store.DeleteState(id)
	return store.Save(c)
}

// RunNow запускает копирование в фоне; прогресс идёт событиями run:progress и run:done.
func (a *App) RunNow(id string) error {
	m, ok := store.Load().Find(id)
	if !ok {
		return errors.New("зеркало не найдено")
	}
	a.mu.Lock()
	if a.running[id] != nil {
		a.mu.Unlock()
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.running[id] = cancel
	a.mu.Unlock()

	go func() {
		defer func() {
			a.mu.Lock()
			delete(a.running, id)
			a.mu.Unlock()
			cancel()
		}()
		res, err := runner.Run(ctx, m, func(p mirror.Progress) {
			wruntime.EventsEmit(a.ctx, "run:progress", map[string]any{"id": id, "p": p})
		})
		done := map[string]any{"id": id}
		switch {
		case errors.Is(err, mirror.ErrNoMarker):
			done["error"] = "Диск не подключён или папка зеркала недоступна"
		case errors.Is(err, context.Canceled):
			done["error"] = "Остановлено"
		case err != nil:
			done["error"] = err.Error()
		default:
			done["summary"] = runner.Summary(res)
			done["failed"] = len(res.Failed)
		}
		wruntime.EventsEmit(a.ctx, "run:done", done)
	}()
	return nil
}

// Cancel останавливает копирование.
func (a *App) Cancel(id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if c := a.running[id]; c != nil {
		c()
	}
}

// Log — последние строки журнала.
func (a *App) Log() []string { return store.ReadLog(200) }

// Music — включена ли музыка.
func (a *App) Music() bool { return store.Load().Music }

// SetMusic запоминает выбор.
func (a *App) SetMusic(on bool) {
	c := store.Load()
	c.Music = on
	store.Save(c)
}

// Open открывает папку в Finder или Проводнике.
func (a *App) Open(path string) error {
	if _, err := os.Stat(path); err != nil {
		return errors.New("папка недоступна: " + path)
	}
	switch runtime.GOOS {
	case "darwin":
		if out, err := exec.Command("/usr/bin/open", path).CombinedOutput(); err != nil {
			return errors.New("не открылась папка: " + strings.TrimSpace(string(out)))
		}
	case "windows":
		exec.Command("explorer", path).Start() // explorer возвращает код 1 даже при успехе
	}
	return nil
}

// OpenVersions открывает папку версий зеркала.
func (a *App) OpenVersions(id string) error {
	m, ok := store.Load().Find(id)
	if !ok {
		return errors.New("зеркало не найдено")
	}
	if !mirror.HasMarker(m.Dst) {
		return errors.New("диск не подключён или нет доступа к папке зеркала")
	}
	p := filepath.Join(m.Dst, "versions")
	if err := os.MkdirAll(p, 0o755); err != nil {
		return err
	}
	return a.Open(p)
}

// Platform — "darwin" или "windows" (для подсказок в окне).
func (a *App) Platform() string { return runtime.GOOS }
