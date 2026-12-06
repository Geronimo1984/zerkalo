// Чиптюн ZERKALO: своя мелодия, синтезируется на лету (Web Audio), без файлов.
// Квадратная волна с узкой скважностью — ведущая партия, треугольник — бас, шум — хэты.
(function () {
	"use strict";

	var BPM = 138, STEP = 60 / BPM / 4; // шестнадцатые
	var ctx = null, master = null, timer = null, step = 0, nextTime = 0, pulse = null, noiseBuf = null;

	// ноты: "A4", "C#5"; "." — пауза, "-" — тянуть
	var NOTES = { C: 0, "C#": 1, D: 2, "D#": 3, E: 4, F: 5, "F#": 6, G: 7, "G#": 8, A: 9, "A#": 10, B: 11 };
	function freq(n) {
		var m = /^([A-G]#?)(\d)$/.exec(n);
		return 440 * Math.pow(2, (NOTES[m[1]] + (+m[2] + 1) * 12 - 69) / 12);
	}
	function seq(s) { return s.trim().split(/\s+/); }

	// 4 такта по 16 шагов; аккорды Am – F – C – G
	var LEAD = seq(
		"A4 . C5 . E5 - D5 C5 . B4 . C5 - . E4 . " +
		"F4 . A4 . C5 - B4 A4 . G4 . A4 - . . . " +
		"E5 . G5 . E5 - D5 C5 . D5 . E5 - G5 . . " +
		"D5 - . B4 . G4 . B4 D5 - C5 B4 . A4 - - "
	);
	var LEAD2 = seq(
		"E5 . A5 . G5 - E5 D5 . C5 . D5 E5 . C5 . " +
		"A4 . C5 . F5 - E5 C5 . A4 . C5 - . . . " +
		"G5 . E5 . C5 - E5 G5 . A5 . G5 - E5 . . " +
		"D5 . G5 . F#5 - D5 B4 . D5 . G4 - . . . "
	);
	var BASS_ROOTS = ["A2", "F2", "C3", "G2"];
	var ARP = [["A4", "C5", "E5"], ["F4", "A4", "C5"], ["C5", "E5", "G5"], ["G4", "B4", "D5"]];

	function makePulse(duty) {
		var n = 64, real = new Float32Array(n), imag = new Float32Array(n);
		for (var k = 1; k < n; k++) { real[k] = (2 / (k * Math.PI)) * Math.sin(k * Math.PI * duty); }
		return ctx.createPeriodicWave(real, imag);
	}

	function tone(type, f, t, dur, vol, wave) {
		var o = ctx.createOscillator(), g = ctx.createGain();
		if (wave) { o.setPeriodicWave(wave); } else { o.type = type; }
		o.frequency.setValueAtTime(f, t);
		g.gain.setValueAtTime(vol, t);
		g.gain.exponentialRampToValueAtTime(0.0008, t + dur);
		o.connect(g); g.connect(master);
		o.start(t); o.stop(t + dur + 0.02);
	}

	function noise(t, dur, vol, hp) {
		var s = ctx.createBufferSource(), f = ctx.createBiquadFilter(), g = ctx.createGain();
		s.buffer = noiseBuf; f.type = "highpass"; f.frequency.value = hp;
		g.gain.setValueAtTime(vol, t); g.gain.exponentialRampToValueAtTime(0.0008, t + dur);
		s.connect(f); f.connect(g); g.connect(master);
		s.start(t); s.stop(t + dur + 0.02);
	}

	function kick(t) {
		var o = ctx.createOscillator(), g = ctx.createGain();
		o.frequency.setValueAtTime(150, t); o.frequency.exponentialRampToValueAtTime(40, t + 0.12);
		g.gain.setValueAtTime(0.5, t); g.gain.exponentialRampToValueAtTime(0.001, t + 0.15);
		o.connect(g); g.connect(master); o.start(t); o.stop(t + 0.16);
	}

	// длина ноты: сколько шагов «-» идёт следом
	function holdLen(pat, i) { var n = 1; while (pat[(i + n) % pat.length] === "-") { n++; } return n; }

	function play(s, t) {
		var loop = Math.floor(s / 64) % 4, i = s % 64, bar = Math.floor(i / 16), inBar = i % 16;
		var lead = loop === 2 || loop === 3 ? LEAD2 : LEAD;
		var n = lead[i];
		if (loop > 0 && n !== "." && n !== "-") { tone(null, freq(n), t, holdLen(lead, i) * STEP * 0.95, 0.09, pulse); }
		if (loop === 0 || loop === 3) { // арпеджио-переливы, как у старых трекеров
			var a = ARP[bar][s % 3];
			tone("square", freq(a) * 2, t, STEP * 0.8, 0.025);
		}
		var root = BASS_ROOTS[bar];
		if (inBar % 2 === 0) {
			var bf = freq(root) * (inBar % 4 === 2 ? 2 : 1);
			tone("triangle", bf, t, STEP * 1.8, 0.28);
		}
		if (loop > 0) {
			if (inBar % 8 === 0) { kick(t); }
			if (inBar % 8 === 4) { noise(t, 0.12, 0.18, 1500); }
			if (inBar % 2 === 1) { noise(t, 0.04, 0.06, 7000); }
		}
	}

	function tick() {
		while (nextTime < ctx.currentTime + 0.12) {
			play(step, nextTime);
			nextTime += STEP;
			step++;
		}
	}

	function init() {
		if (ctx) { return; }
		var AC = window.AudioContext || window.webkitAudioContext;
		ctx = new AC();
		master = ctx.createGain(); master.gain.value = 0.55; master.connect(ctx.destination);
		pulse = makePulse(0.25);
		noiseBuf = ctx.createBuffer(1, ctx.sampleRate * 0.5, ctx.sampleRate);
		var d = noiseBuf.getChannelData(0);
		for (var i = 0; i < d.length; i++) { d[i] = Math.random() * 2 - 1; }
	}

	window.Chiptune = {
		start: function () {
			init();
			if (timer) { return; }
			if (ctx.state === "suspended") { ctx.resume(); }
			step = 0; nextTime = ctx.currentTime + 0.08;
			timer = setInterval(tick, 25);
		},
		stop: function () {
			if (timer) { clearInterval(timer); timer = null; }
			if (ctx) { ctx.suspend(); }
		},
		// браузер мог не дать звук без действия пользователя
		blocked: function () { return !ctx || ctx.state !== "running"; },
		playing: function () { return !!timer; }
	};
})();
