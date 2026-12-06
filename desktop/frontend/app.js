(function () {
	"use strict";

	// Мост к Go: window.go.main.App.* есть в Wails; в обычном браузере — демо-заглушка для предпросмотра.
	var api = (window.go && window.go.main && window.go.main.App) || demoApi();
	function on(name, fn) { if (window.runtime && window.runtime.EventsOn) { window.runtime.EventsOn(name, fn); } }
	function $(id) { return document.getElementById(id); }
	function esc(s) { return String(s == null ? "" : s).replace(/[&<>"]/g, function (c) { return { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[c]; }); }

	var mirrors = [], selected = null, editing = null, progress = {};

	// ---------- время «назад» ----------
	function plural(n, a, b, c) { n = Math.abs(n) % 100; var d = n % 10; if (n > 10 && n < 20) return c; if (d > 1 && d < 5) return b; if (d === 1) return a; return c; }
	function ago(iso) {
		if (!iso || iso.indexOf("0001-") === 0) { return "никогда"; }
		var s = Math.max(0, (Date.now() - new Date(iso).getTime()) / 1000);
		if (s < 60) return "только что";
		var m = Math.floor(s / 60); if (m < 60) return m + " " + plural(m, "минуту", "минуты", "минут") + " назад";
		var h = Math.floor(m / 60); if (h < 24) return h + " " + plural(h, "час", "часа", "часов") + " назад";
		var d = Math.floor(h / 24); return d + " " + plural(d, "день", "дня", "дней") + " назад";
	}
	function bytes(n) { if (n >= 1073741824) return (n / 1073741824).toFixed(1) + " ГБ"; if (n >= 1048576) return (n / 1048576).toFixed(1) + " МБ"; if (n >= 1024) return Math.round(n / 1024) + " КБ"; return n + " Б"; }

	function ledOf(m) {
		if (m.running) return "run";
		if (m.state.lastError) return "err";
		if (!m.connected) return "off";
		if (!m.state.lastOk || m.state.lastOk.indexOf("0001-") === 0) return "idle";
		return "ok";
	}

	// ---------- список и подробности ----------
	function refresh() {
		return Promise.resolve(api.Mirrors()).then(function (list) {
			mirrors = list || [];
			if (!mirrors.some(function (m) { return m.id === selected; })) { selected = mirrors.length ? mirrors[0].id : null; }
			renderList(); renderDetail(); renderButtons();
		});
	}

	function current() { return mirrors.filter(function (m) { return m.id === selected; })[0]; }

	function renderList() {
		$("list").innerHTML = mirrors.length ? mirrors.map(function (m) {
			return '<div class="item' + (m.id === selected ? " sel" : "") + '" data-id="' + m.id + '">' +
				'<span class="led ' + ledOf(m) + '"></span><span class="name">' + esc(m.name) + '</span>' +
				'<span class="ago">' + esc(m.running ? "копирую" : ago(m.state.lastOk).replace(" назад", "")) + "</span></div>";
		}).join("") : '<div class="empty">пусто</div>';
	}

	function renderDetail() {
		var m = current();
		if (!m) { $("detail").innerHTML = '<div class="empty">Нет зеркал.<br>Нажми «+ НОВОЕ ЗЕРКАЛО».</div>'; return; }
		var status, cls;
		if (m.running) { status = "КОПИРУЮ..."; cls = "good"; }
		else if (m.state.lastError) { status = "ОШИБКА: " + m.state.lastError; cls = "bad"; }
		else if (!m.connected) { status = "ДИСК НЕ ПОДКЛЮЧЁН"; cls = "warn"; }
		else { status = "OK"; cls = "good"; }
		$("detail").innerHTML = '<div class="kv">' +
			'<span class="k">СТАТУС</span><span class="v ' + cls + '" title="' + esc(status) + '">' + esc(status) + "</span>" +
			'<span class="k">ОТКУДА</span><span class="v link" data-open="' + esc(m.src) + '" title="' + esc(m.src) + '">' + esc(m.src) + "</span>" +
			'<span class="k">КУДА</span><span class="v link" data-open="' + esc(m.dst) + '" title="' + esc(m.dst) + '">' + esc(m.dst) + "</span>" +
			'<span class="k">ПОСЛЕДНЯЯ</span><span class="v">' + esc(ago(m.state.lastOk)) + "</span>" +
			'<span class="k">ИТОГ</span><span class="v" title="' + esc(m.state.lastResult) + '">' + esc(m.state.lastResult || "—") + "</span>" +
			'<span class="k">АВТОЗАПУСК</span><span class="v ' + (m.enabled && m.scheduled ? "good" : "warn") + '">' +
			(m.enabled ? (m.scheduled ? "каждые " + m.intervalMin + " мин" : "НЕ НАСТРОЕН") : "выключен") + "</span>" +
			'<span class="k">ВЕРСИИ</span><span class="v">' + (m.connected ? m.versions + " сним., храню " + m.keepDays + " дн." : "—") + "</span>" +
			"</div>";
	}

	function renderButtons() {
		var m = current();
		$("runBtn").disabled = !m || m.running;
		$("stopBtn").disabled = !m || !m.running;
		$("verBtn").disabled = !m || !m.connected;
		$("editBtn").disabled = !m;
		if (!m || !m.running) { setProgress(null); }
	}

	function setProgress(p) {
		if (!p) { $("progressFill").style.width = "0%"; $("progressText").textContent = "ГОТОВ К РАБОТЕ"; return; }
		if (p.Stage === "scan") { $("progressFill").style.width = "3%"; $("progressText").textContent = "СКАНИРУЮ ФАЙЛЫ..."; return; }
		var pct = p.BytesTotal > 0 ? Math.round(p.BytesDone / p.BytesTotal * 100) : (p.FilesTotal ? Math.round(p.FilesDone / p.FilesTotal * 100) : 100);
		$("progressFill").style.width = pct + "%";
		$("progressText").textContent = p.Stage === "done" ? "ГОТОВО 100%" :
			pct + "%  " + p.FilesDone + "/" + p.FilesTotal + "  " + bytes(p.BytesDone) + " / " + bytes(p.BytesTotal) + "  " + (p.File || "");
	}

	// ---------- NFO с журналом ----------
	var NFO_HEAD = [
		"  ▄███████▄ ▄██████ ▄██████▄ ██   ▄█ ▄██████▄ ██      ▄██████▄",
		"       ▄██▀ ██      ██    ██ ██ ▄█▀  ██    ██ ██      ██    ██",
		"     ▄██▀   ██████  ██████▀  ████▄   ████████ ██      ██    ██",
		"   ▄██▀     ██      ██  ▀██▄ ██  ▀█▄ ██    ██ ██      ██    ██",
		"  ████████▀ ▀██████ ██    ██ ██    █ ██    ██ ███████ ▀██████▀",
		"",
		"  ╔══════════════════════════════════════════════════════════╗",
		"  ║  RELEASE : ZERKALO.v1.0-GRN       TYPE : MIRROR ENGINE   ║",
		"  ║  OS      : macOS / Windows        PROTECTION : .zerkalo  ║",
		"  ╚══════════════════════════════════════════════════════════╝",
		""
	];
	function renderNfo() {
		Promise.resolve(api.Log()).then(function (lines) {
			lines = lines || [];
			var body = lines.length ? lines.slice(-60).map(function (l) {
				var c = /ОШИБКА|не скопирован|копии нет/.test(l) ? "bad" : (/настроено|новых [1-9]|изменено [1-9]|удалено [1-9]/.test(l) ? "hl" : "");
				return '  <span class="' + c + '">' + esc(l) + "</span>";
			}).join("\n") : '  <span class="dim">журнал пуст: здесь появятся копирования и ошибки</span>';
			var el = $("nfo");
			el.innerHTML = '<span class="hl">' + esc(NFO_HEAD.join("\n")) + "</span>\n" + body + "\n";
			el.scrollTop = el.scrollHeight;
		});
	}

	// ---------- диалог ----------
	function openDialog(m) {
		editing = m;
		$("dlgTitle").textContent = m.id ? "[ ЗЕРКАЛО: " + m.name + " ]" : "[ НОВОЕ ЗЕРКАЛО ]";
		$("fName").value = m.name || ""; $("fSrc").value = m.src || ""; $("fDst").value = m.dst || "";
		$("fInterval").value = m.intervalMin; $("fKeep").value = m.keepDays; $("fAlert").value = m.alertDays;
		$("fExcl").value = (m.excludes || []).join(", "); $("fEnabled").checked = !!m.enabled;
		$("delBtn").hidden = !m.id; $("dlgError").textContent = "";
		$("dialog").hidden = false;
	}
	function closeDialog() { $("dialog").hidden = true; editing = null; }

	function saveDialog() {
		var m = Object.assign({}, editing, {
			name: $("fName").value.trim(), src: $("fSrc").value.trim(), dst: $("fDst").value.trim(),
			intervalMin: parseInt($("fInterval").value, 10) || 30, keepDays: parseInt($("fKeep").value, 10) || 0,
			alertDays: parseInt($("fAlert").value, 10) || 0, enabled: $("fEnabled").checked,
			excludes: $("fExcl").value.split(",").map(function (s) { return s.trim(); }).filter(Boolean)
		});
		if (!m.src || !m.dst) { $("dlgError").textContent = "Выбери обе папки: откуда и куда."; return; }
		$("saveBtn").disabled = true;
		Promise.resolve(api.SaveMirror(m)).then(function (saved) {
			selected = saved.id; closeDialog(); refresh(); renderNfo();
		}).catch(function (e) { $("dlgError").textContent = String(e); refresh(); })
			.then(function () { $("saveBtn").disabled = false; });
	}

	// ---------- музыка ----------
	var musicOn = true;
	function setMusicLabel() { $("musicBtn").innerHTML = "&#9835; " + (musicOn ? "ON" : "OFF"); }
	function startMusicIfAllowed() { if (musicOn && !Chiptune.playing()) { Chiptune.start(); } }

	// ---------- события ----------
	$("list").addEventListener("click", function (e) {
		var it = e.target.closest(".item"); if (!it) return;
		selected = it.dataset.id; renderList(); renderDetail(); renderButtons();
		var p = progress[selected]; if (p && current() && current().running) setProgress(p);
	});
	// любая ошибка из Go видна в строке под полосой прогресса, а не теряется молча
	function report(promise) { return Promise.resolve(promise).catch(function (e) { $("progressText").textContent = "ОШИБКА: " + e; }); }
	$("detail").addEventListener("click", function (e) { var t = e.target.closest("[data-open]"); if (t) report(api.Open(t.dataset.open)); });
	$("addBtn").onclick = function () { Promise.resolve(api.NewMirror()).then(openDialog); };
	$("editBtn").onclick = function () { var m = current(); if (m) openDialog(JSON.parse(JSON.stringify(m))); };
	$("runBtn").onclick = function () { var m = current(); if (!m) return; report(api.RunNow(m.id)).then(function () { setTimeout(refresh, 150); }); };
	$("stopBtn").onclick = function () { var m = current(); if (m) api.Cancel(m.id); };
	$("verBtn").onclick = function () { var m = current(); if (m) report(api.OpenVersions(m.id)); };
	$("saveBtn").onclick = saveDialog;
	$("cancelBtn").onclick = closeDialog;
	$("delBtn").onclick = function () {
		if (!editing || !editing.id) return;
		if (!confirm("Убрать зеркало «" + editing.name + "» из списка?\nАвтозапуск отключится. Файлы на диске останутся.")) return;
		Promise.resolve(api.DeleteMirror(editing.id)).then(function () { closeDialog(); refresh(); renderNfo(); });
	};
	document.querySelectorAll("[data-pick]").forEach(function (b) {
		b.onclick = function () {
			var target = $(b.dataset.pick);
			Promise.resolve(api.ChooseFolder(b.dataset.pick === "fSrc" ? "Откуда копировать" : "Куда класть зеркало")).then(function (p) {
				if (!p) return; target.value = p;
				if (b.dataset.pick === "fSrc" && !$("fName").value) { $("fName").value = p.split(/[\\/]/).pop(); }
			}).catch(function (e) { $("dlgError").textContent = "Выбор папки: " + e; });
		};
	});
	$("musicBtn").onclick = function () {
		musicOn = !musicOn; setMusicLabel(); api.SetMusic(musicOn);
		if (musicOn) Chiptune.start(); else Chiptune.stop();
	};
	$("minBtn").onclick = function () { if (window.runtime) window.runtime.WindowMinimise(); };
	$("closeBtn").onclick = function () { if (window.runtime) window.runtime.Quit(); else window.close(); };
	// WebView может не дать звук до первого действия — тогда музыка стартует по первому клику или клавише.
	["pointerdown", "keydown"].forEach(function (ev) { document.addEventListener(ev, startMusicIfAllowed, { once: false, capture: true }); });

	on("run:progress", function (d) { progress[d.id] = d.p; if (d.id === selected) setProgress(d.p); });
	on("run:done", function (d) {
		delete progress[d.id];
		refresh().then(function () {
			if (d.id === selected) {
				$("progressFill").style.width = d.error ? "0%" : "100%";
				$("progressText").textContent = d.error ? "СТОП: " + d.error : "ГОТОВО: " + d.summary;
			}
		});
		renderNfo();
	});

	$("scrollText").textContent =
		"*** ZERKALO.v1.0-GRN *** ЗЕРКАЛА ПАПОК С ВЕРСИЯМИ *** ВСЁ ИЗМЕНЁННОЕ И УДАЛЁННОЕ ЖИВЁТ В versions/ *** " +
		"НЕТ ДИСКА — НЕТ ПРОБЛЕМ: ПРОСТО ЖДЁМ *** БЕЗ МЕТКИ .zerkalo НИ ОДИН БАЙТ НЕ ЗАПИШЕТСЯ *** " +
		"GREETZ: ВСЕМ, КТО ХОТЬ РАЗ ТЕРЯЛ ФАЙЛЫ *** ДЕЛАЙТЕ БЭКАПЫ ***";

	Promise.resolve(api.Music()).then(function (m) { musicOn = !!m; setMusicLabel(); startMusicIfAllowed(); });
	Promise.resolve(api.Platform ? api.Platform() : "").then(function (os) { if (os === "darwin") document.body.classList.add("mac"); });
	refresh(); renderNfo();
	setInterval(function () { refresh(); }, 15000);

	// ---------- демо для предпросмотра в браузере ----------
	function demoApi() {
		var now = Date.now();
		var list = [
			{ id: "a1", name: "Документы → Backup", src: "/Users/me/Documents", dst: "/Volumes/Backup/Документы", intervalMin: 30, keepDays: 7, alertDays: 3,
				excludes: ["node_modules", ".venv"], enabled: true, connected: true, scheduled: true, running: false, versions: 4,
				state: { lastOk: new Date(now - 12 * 60000).toISOString(), lastResult: "новых 3, изменено 12, удалено 1, 4.2 МБ, версий очищено 0, за 3s", lastError: "" } },
			{ id: "b2", name: "Фото", src: "/Users/me/Pictures", dst: "/Volumes/Old/Фото", intervalMin: 60, keepDays: 14, alertDays: 3,
				excludes: [], enabled: true, connected: false, scheduled: true, running: false, versions: 0,
				state: { lastOk: new Date(now - 4 * 86400000).toISOString(), lastResult: "", lastError: "" } }
		];
		var log = ["2026-12-06 21:16:26 [Документы → Backup] настроено: каждые 30 мин", "2026-12-06 21:46:30 [Документы → Backup] новых 3, изменено 12, удалено 1, 4.2 МБ, за 3s", "2026-12-06 22:00:01 [Фото] копии нет уже 4 дн. Подключите диск."];
		return {
			Mirrors: function () { return JSON.parse(JSON.stringify(list)); },
			NewMirror: function () { return { intervalMin: 30, keepDays: 7, alertDays: 3, enabled: true, excludes: ["node_modules", ".venv", ".DS_Store", "._*"] }; },
			SaveMirror: function (m) { if (!m.id) { m.id = "n" + Date.now(); m.state = { lastOk: "" }; list.push(m); } return m; },
			DeleteMirror: function (id) { list = list.filter(function (m) { return m.id !== id; }); },
			RunNow: function () {}, Cancel: function () {}, Log: function () { return log; },
			Music: function () { return true; }, SetMusic: function () {}, Open: function () {}, OpenVersions: function () {},
			ChooseFolder: function () { return "/Users/me/Documents"; }
		};
	}
})();
