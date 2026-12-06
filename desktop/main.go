// ZERKALO.v1.0-GRN — зеркалирование папок на диск с версиями и автозапуском.
//
// Без аргументов открывает окно. «--run <id>» — фоновый прогон одного зеркала без окна
// (так программу запускает launchd или «Планировщик заданий»). «--install <id>» — заново
// настроить автозапуск зеркала.
package main

import (
	"context"
	"embed"
	"io/fs"
	"os"
	goruntime "runtime"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"

	"zerkalo/internal/runner"
	"zerkalo/internal/schedule"
	"zerkalo/internal/store"
)

//go:embed all:frontend
var assets embed.FS

//go:embed appicon.png
var appIcon []byte

func main() {
	if len(os.Args) >= 3 && os.Args[1] == "--run" {
		os.Exit(headless(os.Args[2]))
	}
	if len(os.Args) >= 3 && os.Args[1] == "--install" {
		os.Exit(install(os.Args[2]))
	}
	app := newApp()
	frontend, _ := fs.Sub(assets, "frontend")
	err := wails.Run(&options.App{
		Title:            "ZERKALO.v1.0-GRN",
		Width:            760,
		Height:           600,
		MinWidth:         760,
		MinHeight:        600,
		// На Mac окно с рамкой, но со скрытым заголовком: у окна без рамки не показывается
		// системный диалог выбора папки (он крепится к окну «шторкой»). На Windows рамку убираем.
		Frameless:        goruntime.GOOS != "darwin",
		AssetServer:      &assetserver.Options{Assets: frontend},
		BackgroundColour: &options.RGBA{R: 16, G: 18, B: 20, A: 1},
		OnStartup:        app.startup,
		Bind:             []interface{}{app},
		Mac: &mac.Options{
			TitleBar: mac.TitleBarHiddenInset(),
			About:    &mac.AboutInfo{Title: "ZERKALO.v1.0-GRN", Message: "Зеркала папок с версиями"},
		},
	})
	if err != nil {
		println("Ошибка:", err.Error())
	}
}

// install — заново настроить автозапуск зеркала из настроек (для починки без окна).
func install(id string) int {
	m, ok := store.Load().Find(id)
	if !ok {
		println("зеркало не найдено:", id)
		return 1
	}
	exe, err := executable()
	if err == nil {
		err = schedule.Install(m.ID, m.IntervalMin, exe)
	}
	if err != nil {
		println("ошибка:", err.Error())
		return 1
	}
	println("автозапуск настроен:", m.Name)
	return 0
}

// headless — один фоновый прогон. Код возврата 0, даже если диск не подключён: это норма.
func headless(id string) int {
	m, ok := store.Load().Find(id)
	if !ok || !m.Enabled {
		return 0
	}
	runner.Run(context.Background(), m, nil)
	return 0
}
