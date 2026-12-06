// Package runner — один прогон зеркала с записью состояния, журнала и уведомлениями.
// Общий для фонового запуска (--run) и кнопки «Копировать сейчас».
package runner

import (
	"context"
	"errors"
	"fmt"
	"time"

	"zerkalo/internal/mirror"
	"zerkalo/internal/notify"
	"zerkalo/internal/store"
)

const title = "ZERKALO"

// Run копирует зеркало. Нет диска — тихий пропуск; уведомление только при ошибке
// или если удачной копии нет дольше AlertDays (не чаще раза в сутки).
func Run(ctx context.Context, m store.Mirror, progress func(mirror.Progress)) (*mirror.Result, error) {
	st := store.LoadState(m.ID)
	st.LastRun = time.Now()

	res, err := mirror.Run(ctx, mirror.Options{
		Src: m.Src, Dst: m.Dst, Excludes: m.Excludes, KeepDays: m.KeepDays, Progress: progress,
	})

	switch {
	case errors.Is(err, mirror.ErrNoMarker):
		st.Unavailable = true
		checkStale(m, &st)
	case errors.Is(err, mirror.ErrLocked):
		// уже идёт другой прогон — ничего не трогаем
		return nil, err
	case err != nil:
		st.Unavailable = false
		st.LastError = err.Error()
		store.Log("[%s] ОШИБКА: %s", m.Name, err)
		if !errors.Is(err, context.Canceled) {
			notify.Send(title, m.Name+": "+err.Error())
		}
	default:
		st.Unavailable = false
		st.LastOK = time.Now()
		st.LastResult = Summary(res)
		st.LastError = ""
		if len(res.Failed) > 0 {
			st.LastError = fmt.Sprintf("не скопировано файлов: %d (первый: %s)", len(res.Failed), res.Failed[0])
			notify.Send(title, m.Name+": "+st.LastError)
			for _, f := range res.Failed {
				store.Log("[%s] не скопирован %s", m.Name, f)
			}
		}
		if res.Copied+res.Updated+res.Deleted > 0 || len(res.Failed) > 0 {
			store.Log("[%s] %s", m.Name, st.LastResult)
		}
	}
	store.SaveState(m.ID, st)
	return res, err
}

// checkStale — уведомить, если копии нет дольше заданного срока.
func checkStale(m store.Mirror, st *store.State) {
	if m.AlertDays <= 0 || st.LastOK.IsZero() {
		return
	}
	days := int(time.Since(st.LastOK).Hours() / 24)
	if days < m.AlertDays || time.Since(st.LastAlert) < 24*time.Hour {
		return
	}
	st.LastAlert = time.Now()
	msg := fmt.Sprintf("%s: копии нет уже %d дн. Подключите диск.", m.Name, days)
	store.Log("[%s] %s", m.Name, msg)
	notify.Send(title, msg)
}

// Summary — короткий итог прогона для журнала и окна.
func Summary(r *mirror.Result) string {
	return fmt.Sprintf("новых %d, изменено %d, удалено %d, %s, версий очищено %d, за %s",
		r.Copied, r.Updated, r.Deleted, HumanBytes(r.Bytes), r.Pruned, r.Duration.Round(time.Second))
}

// HumanBytes — размер по-человечески.
func HumanBytes(n int64) string {
	const k = 1024
	switch {
	case n >= k*k*k:
		return fmt.Sprintf("%.1f ГБ", float64(n)/(k*k*k))
	case n >= k*k:
		return fmt.Sprintf("%.1f МБ", float64(n)/(k*k))
	case n >= k:
		return fmt.Sprintf("%.0f КБ", float64(n)/k)
	}
	return fmt.Sprintf("%d Б", n)
}
