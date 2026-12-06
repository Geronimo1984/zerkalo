// Package mirror — движок зеркалирования «папка → папка назначения» в одну сторону.
//
// Раскладка папки назначения:
//
//	<dst>/.zerkalo            метка: без неё копирование запрещено
//	<dst>/current/...         зеркало источника
//	<dst>/versions/<время>/   старые копии изменённых и удалённых файлов
//
// Метка защищает от трёх бед сразу: диск не подключён (путь пуст или ведёт на системный диск),
// выбрана чужая папка с данными, на Windows сменилась буква диска.
package mirror

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/text/unicode/norm"
)

const (
	MarkerName   = ".zerkalo"
	lockName     = ".zerkalo.lock"
	currentDir   = "current"
	versionsDir  = "versions"
	tmpSuffix    = ".zerkalo-tmp"
	stampLayout  = "2006-01-02_150405"
	timeWindow   = 2 * time.Second // FAT хранит время с точностью 2 с
	staleLockAge = 6 * time.Hour
)

var (
	ErrNoMarker    = errors.New("в папке назначения нет метки ZERKALO: диск не подключён или папка чужая")
	ErrEmptySource = errors.New("папка-источник пуста или недоступна: копирование пропущено, чтобы не стереть зеркало")
	ErrLocked      = errors.New("это зеркало уже копируется")
	ErrForeignDst  = errors.New("в папке назначения уже есть чужие файлы: выберите пустую папку")
)

// DefaultExcludes — исключения по умолчанию (имена файлов и папок, шаблоны как в filepath.Match).
var DefaultExcludes = []string{"node_modules", ".venv", ".DS_Store", "._*", "Thumbs.db", "*" + tmpSuffix}

// Options — параметры одного прогона.
type Options struct {
	Src      string
	Dst      string
	Excludes []string
	KeepDays int                // сколько дней хранить версии; 0 — не чистить
	Progress func(Progress)     // может быть nil
	Now      func() time.Time   // для тестов; nil — time.Now
}

// Progress — состояние копирования для полосы прогресса.
type Progress struct {
	Stage      string // "scan", "copy", "done"
	File       string
	BytesDone  int64
	BytesTotal int64
	FilesDone  int
	FilesTotal int
}

// Result — итог прогона.
type Result struct {
	Copied   int
	Updated  int
	Deleted  int
	Bytes    int64
	Pruned   int
	Failed   []string
	Duration time.Duration
}

// Marker — содержимое метки папки назначения.
type Marker struct {
	ID      string    `json:"id"`
	Created time.Time `json:"created"`
}

// Init ставит метку в папку назначения. Разрешено, если папка пуста, уже помечена
// или содержит только раскладку ZERKALO (current/ и versions/) — например, от прежнего скрипта.
func Init(dst, id string) error {
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(dst, MarkerName)); err == nil {
		return nil
	}
	entries, err := os.ReadDir(dst)
	if err != nil {
		return err
	}
	for _, e := range entries {
		n := e.Name()
		if n == currentDir || n == versionsDir || isJunk(n) {
			continue
		}
		return ErrForeignDst
	}
	data, _ := json.MarshalIndent(Marker{ID: id, Created: time.Now()}, "", "  ")
	return os.WriteFile(filepath.Join(dst, MarkerName), data, 0o644)
}

// HasMarker — подключено ли назначение (есть метка).
func HasMarker(dst string) bool {
	_, err := os.Stat(filepath.Join(dst, MarkerName))
	return err == nil
}

func isJunk(name string) bool {
	return name == ".DS_Store" || strings.HasPrefix(name, "._") || name == ".Spotlight-V100" ||
		name == ".Trashes" || name == ".fseventsd" || name == ".TemporaryItems" || name == lockName
}

type entry struct {
	rel   string // путь как на диске (через /)
	isDir bool
	size  int64
	mtime time.Time
}

// key — ключ сравнения: NFC и нижний регистр не берём (регистр важен), только нормализация Unicode,
// иначе «й» из APFS (NFD) и из exFAT (NFC) считались бы разными файлами и копировались бы бесконечно.
func key(rel string) string { return norm.NFC.String(rel) }

// Run выполняет один прогон зеркала.
func Run(ctx context.Context, o Options) (*Result, error) {
	start := time.Now()
	now := time.Now
	if o.Now != nil {
		now = o.Now
	}
	if o.Excludes == nil {
		o.Excludes = DefaultExcludes
	}
	report := func(p Progress) {
		if o.Progress != nil {
			o.Progress(p)
		}
	}

	if !HasMarker(o.Dst) {
		return nil, ErrNoMarker
	}
	if !sourceUsable(o.Src) {
		return nil, ErrEmptySource
	}
	unlock, err := lock(o.Dst)
	if err != nil {
		return nil, err
	}
	defer unlock()

	cur := filepath.Join(o.Dst, currentDir)
	if err := os.MkdirAll(cur, 0o755); err != nil {
		return nil, err
	}

	report(Progress{Stage: "scan"})
	srcList, err := scan(ctx, o.Src, o.Excludes)
	if err != nil {
		return nil, fmt.Errorf("чтение источника: %w", err)
	}
	dstList, err := scan(ctx, cur, o.Excludes)
	if err != nil {
		return nil, fmt.Errorf("чтение зеркала: %w", err)
	}
	srcMap := toMap(srcList)
	dstMap := toMap(dstList)

	res := &Result{}
	stamp := now().Format(stampLayout)
	verRoot := filepath.Join(o.Dst, versionsDir, stamp)

	// 1. Убрать из зеркала то, чего нет в источнике или что сменило тип (файл ↔ папка).
	//    Сначала удаления, потом копирование: так переименование только регистра тоже проходит.
	for _, d := range dstList {
		s, ok := srcMap[key(d.rel)]
		if ok && s.isDir == d.isDir {
			continue
		}
		if parentGone(d.rel, srcMap, dstMap) {
			continue // переедет вместе с родительской папкой
		}
		if err := moveToVersions(cur, verRoot, d.rel); err != nil {
			res.Failed = append(res.Failed, d.rel+": "+err.Error())
			continue
		}
		res.Deleted++
	}

	// 2. Создать папки и посчитать, что копировать.
	var todo []entry
	var total int64
	for _, s := range srcList {
		if s.isDir {
			if err := os.MkdirAll(filepath.Join(cur, filepath.FromSlash(s.rel)), 0o755); err != nil {
				res.Failed = append(res.Failed, s.rel+": "+err.Error())
			}
			continue
		}
		d, ok := dstMap[key(s.rel)]
		if ok && !d.isDir && d.size == s.size && absDur(d.mtime.Sub(s.mtime)) <= timeWindow {
			continue
		}
		todo = append(todo, s)
		total += s.size
	}

	// 3. Копирование. Старая версия файла перед заменой уходит в versions.
	var done int64
	for i, s := range todo {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		report(Progress{Stage: "copy", File: s.rel, BytesDone: done, BytesTotal: total, FilesDone: i, FilesTotal: len(todo)})
		d, existed := dstMap[key(s.rel)]
		if existed && !d.isDir {
			if err := moveToVersions(cur, verRoot, d.rel); err != nil {
				res.Failed = append(res.Failed, s.rel+": "+err.Error())
				continue
			}
		}
		n, err := copyFile(ctx, filepath.Join(o.Src, filepath.FromSlash(s.rel)), filepath.Join(cur, filepath.FromSlash(s.rel)), s.mtime)
		if err != nil {
			res.Failed = append(res.Failed, s.rel+": "+err.Error())
			continue
		}
		done += n
		res.Bytes += n
		if existed && !d.isDir {
			res.Updated++
		} else {
			res.Copied++
		}
	}
	report(Progress{Stage: "done", BytesDone: done, BytesTotal: total, FilesDone: len(todo), FilesTotal: len(todo)})

	if o.KeepDays > 0 {
		res.Pruned = pruneVersions(filepath.Join(o.Dst, versionsDir), now().AddDate(0, 0, -o.KeepDays))
	}
	res.Duration = time.Since(start)
	return res, nil
}

// sourceUsable — источник существует, это папка и в ней есть хоть что-то.
func sourceUsable(src string) bool {
	f, err := os.Open(src)
	if err != nil {
		return false
	}
	defer f.Close()
	names, err := f.Readdirnames(1)
	return err == nil && len(names) > 0
}

func lock(dst string) (func(), error) {
	p := filepath.Join(dst, lockName)
	if st, err := os.Stat(p); err == nil {
		// осталась от прерванного прогона: процесс уже не живёт или блокировка слишком старая
		b, _ := os.ReadFile(p)
		pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
		if time.Since(st.ModTime()) > staleLockAge || (pid > 0 && !processAlive(pid)) {
			os.Remove(p)
		}
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		if os.IsExist(err) {
			return nil, ErrLocked
		}
		return nil, err
	}
	fmt.Fprintf(f, "%d\n", os.Getpid())
	f.Close()
	return func() { os.Remove(p) }, nil
}

func excluded(name string, patterns []string) bool {
	for _, p := range patterns {
		if ok, _ := filepath.Match(p, name); ok {
			return true
		}
	}
	return false
}

// scan обходит папку; исключённые имена пропускаются целиком (папка — со всем содержимым).
// Символьные ссылки не копируются: они могут вести за пределы источника.
func scan(ctx context.Context, root string, excludes []string) ([]entry, error) {
	var out []entry
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == root {
				return err
			}
			return nil // нечитаемый элемент пропускаем, прогон не роняем
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if p == root {
			return nil
		}
		if excluded(d.Name(), excludes) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 || !(d.IsDir() || d.Type().IsRegular()) {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		out = append(out, entry{rel: filepath.ToSlash(rel), isDir: d.IsDir(), size: info.Size(), mtime: info.ModTime()})
		return nil
	})
	return out, err
}

func toMap(list []entry) map[string]entry {
	m := make(map[string]entry, len(list))
	for _, e := range list {
		m[key(e.rel)] = e
	}
	return m
}

// parentGone — какая-то родительская папка этого элемента сама уезжает в versions.
func parentGone(rel string, srcMap, dstMap map[string]entry) bool {
	for p := pathParent(rel); p != ""; p = pathParent(p) {
		d, inDst := dstMap[key(p)]
		s, inSrc := srcMap[key(p)]
		if inDst && (!inSrc || s.isDir != d.isDir) {
			return true
		}
	}
	return false
}

func pathParent(rel string) string {
	i := strings.LastIndex(rel, "/")
	if i < 0 {
		return ""
	}
	return rel[:i]
}

// moveToVersions переносит элемент зеркала в папку версий того же диска (переименованием, без копирования).
func moveToVersions(cur, verRoot, rel string) error {
	from := filepath.Join(cur, filepath.FromSlash(rel))
	to := filepath.Join(verRoot, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	if _, err := os.Stat(to); err == nil {
		os.RemoveAll(to) // тот же файл уже сохранён в этом прогоне
	}
	return os.Rename(from, to)
}

// copyFile пишет во временный файл и переименовывает: обрыв посередине не оставит битую копию.
func copyFile(ctx context.Context, from, to string, mtime time.Time) (int64, error) {
	in, err := os.Open(from)
	if err != nil {
		return 0, err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return 0, err
	}
	tmp := to + tmpSuffix
	out, err := os.Create(tmp)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(out, &ctxReader{ctx: ctx, r: in})
	if err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chtimes(tmp, mtime, mtime)
	}
	if err == nil {
		err = os.Rename(tmp, to)
	}
	if err != nil {
		os.Remove(tmp)
		return 0, err
	}
	return n, nil
}

type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c *ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

// pruneVersions удаляет снимки версий старше границы (по имени папки).
func pruneVersions(root string, before time.Time) int {
	entries, err := os.ReadDir(root)
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		t, err := parseStamp(e.Name())
		if err != nil || !t.Before(before) {
			continue
		}
		if os.RemoveAll(filepath.Join(root, e.Name())) == nil {
			n++
		}
	}
	return n
}

// parseStamp понимает и свой формат, и формат прежнего скрипта (без секунд).
func parseStamp(s string) (time.Time, error) {
	if t, err := time.ParseInLocation(stampLayout, s, time.Local); err == nil {
		return t, nil
	}
	return time.ParseInLocation("2006-01-02_1504", s, time.Local)
}

// Versions — список снимков версий, новые первыми.
func Versions(dst string) []string {
	entries, _ := os.ReadDir(filepath.Join(dst, versionsDir))
	var out []string
	for _, e := range entries {
		if _, err := parseStamp(e.Name()); e.IsDir() && err == nil {
			out = append(out, e.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(out)))
	return out
}

func absDur(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}
