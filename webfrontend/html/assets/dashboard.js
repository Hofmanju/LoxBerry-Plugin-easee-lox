/* Easee-Lox Dashboard: zeigt nur an, setzt nichts.
 * Bewusst ES5 ohne fetch und Intl: laeuft auch auf alten Wand-Tablets (iOS 9). */
window.EASEEDASH = (function () {
  'use strict';
  var POLL_MS = 5000, STALE_S = 60;

  function num(v, d) {
    if (v === null || v === undefined || isNaN(v)) return '–';
    var s = Math.abs(v).toFixed(d).split('.');
    s[0] = s[0].replace(/\B(?=(\d{3})+(?!\d))/g, '.');
    s = s.join(',');
    return (v < 0 && /[1-9]/.test(s) ? '−' : '') + s;
  }
  function known(v) { return v !== null && v !== undefined; }
  // Leistung als [Zahl, Einheit], ab 1 kW in kW
  function power(w) {
    if (!known(w)) return ['–', ''];
    return Math.abs(w) >= 1000 ? [num(w / 1000, 2), 'kW'] : [num(w, 0), 'W'];
  }
  function amps(a) { return num(a, a === Math.round(a) ? 0 : 1) + ' A'; }
  function duration(min) {
    var h = Math.floor(min / 60), m = min % 60;
    return (h ? h + ' h' : '') + (h && m ? ' ' : '') + (m || !h ? m + ' min' : '');
  }

  var HTML =
    '<div class="ed-head"><div class="ed-title">Wallbox<span class="ed-mode" data-id="mode">–</span></div><div class="ed-time" data-id="time"></div></div>' +
    '<div class="ed-alert" data-id="alert" role="status"></div>' +
    '<div class="ed-cols"><div class="ed-col">' +
      '<div class="ed-card"><div class="ed-k"><span class="ed-dot" data-id="dot"></span><span data-id="status">–</span></div>' +
        '<div class="ed-hero" data-id="power">–</div><div class="ed-s" data-id="power-s"></div></div>' +
      '<div class="ed-card"><div class="ed-k">Phasen</div>' + phaseRow(1) + phaseRow(2) + phaseRow(3) +
        '<div class="ed-s" data-id="phases-s" style="margin-top:12px"></div></div>' +
    '</div><div class="ed-col">' +
      '<div class="ed-card"><div class="ed-k" data-id="plan-k">Zielladung</div><div class="ed-big" data-id="plan">–</div>' +
        '<div class="ed-line" data-id="plan-l"></div><div class="ed-s" data-id="plan-s"></div></div>' +
      '<div class="ed-card"><div class="ed-k" data-id="ctl-k">Regelung</div><div class="ed-big" data-id="ctl">–</div>' +
        '<div class="ed-line" data-id="ctl-l"></div><div class="ed-s" data-id="ctl-s"></div></div>' +
    '</div></div><div class="ed-card ed-hist"><div class="ed-hist-head"><div class="ed-k">Ladeverlauf</div><div class="ed-range" role="group" aria-label="Zeitraum">' +
      range(1) + range(6) + range(12) + range(24) + '</div></div>' +
      '<div class="ed-read" data-id="h-read"></div><div class="ed-plot" data-id="h-plot"></div>' +
      '<div class="ed-legend"><span><i class="p1"></i>1\u2011phasig <b data-id="h-1"></b></span><span><i class="p3"></i>3\u2011phasig <b data-id="h-3"></b></span>' +
      '<span data-id="h-gap"><i class="gap"></i>keine Aufzeichnung</span></div></div><div class="ed-tiles">' +
      tile('grid', 'Netz') + tile('surplus', 'Überschuss') + tile('bat', 'Hausspeicher') + tile('car', 'Fahrzeug') + tile('session', 'Diese Ladung') +
    '</div><div class="ed-card ed-energy"><div class="ed-k">Geladene Energie</div><div class="ed-sums">' +
      sum('day', 'Heute') + sum('week', 'Diese Woche') + sum('month', 'Dieser Monat') + sum('year', 'Dieses Jahr') +
    '</div><div class="ed-s" data-id="e-note"></div></div><div class="ed-note" data-id="note"></div>';
  function sum(id, name) {
    return '<div class="ed-sum"><div class="ed-k">' + name + '</div><div class="ed-v" data-id="e-' + id + '">–</div></div>';
  }
  function range(h) { return '<button type="button" data-role="none" data-hours="' + h + '">' + h + ' h</button>'; }
  function phaseRow(n) {
    return '<div class="ed-phase"><span class="n">L' + n + '</span><div class="ed-track"><div class="ed-bar" data-id="bar' + n + '"></div><div class="ed-tick" data-id="tick' + n + '"></div></div>' +
      '<span class="a" data-id="a' + n + '">–</span><span class="u" data-id="u' + n + '"></span></div>';
  }
  function tile(id, name) {
    return '<div class="ed-tile"><div><div class="ed-k"><span class="ed-dot" data-id="' + id + '-d"></span>' + name + '</div><div class="ed-v" data-id="' + id + '">–</div><div class="ed-s" data-id="' + id + '-s"></div></div></div>';
  }

  function init(opt) {
    var root = document.createElement('div'), el = {}, i, list, busy = false, lastOk = 0, wasStale = false;
    root.className = 'ed' + (opt.full ? '' : ' embedded');
    root.innerHTML = HTML;
    opt.el.appendChild(root);
    list = root.querySelectorAll('[data-id]');
    for (i = 0; i < list.length; i++) el[list[i].getAttribute('data-id')] = list[i];

    function text(id, s) { if (el[id].textContent !== s) el[id].textContent = s; }
    function value(id, pair) { // Zahl gross, Einheit klein
      el[id].textContent = pair[0];
      if (pair[1]) { var u = document.createElement('small'); u.textContent = pair[1]; el[id].appendChild(u); }
    }
    function dot(id, cls) { el[id].className = 'ed-dot ' + cls; }
    function alertText(s) { text('alert', s); el.alert.className = 'ed-alert' + (s ? ' show' : ''); }
    function stale(on, why) {
      wasStale = on;
      root.className = 'ed' + (opt.full ? '' : ' embedded') + (on ? ' stale' : '');
      if (on) alertText(why);
    }

    function showPhases(d) {
      var cur = d.currents || [], lim = d.limits || [], scale = Math.max(16, d.max_a || 0), n, a, l, ticks = [];
      for (n = 1; n <= 3; n++) {
        a = cur[n - 1];
        text('a' + n, known(a) ? num(a, 1) + ' A' : '–');
        text('u' + n, known(d.voltages[n - 1]) ? num(d.voltages[n - 1], 0) + ' V' : '');
        el['bar' + n].style.width = (known(a) ? Math.min(100, Math.max(0, a / scale * 100)) : 0) + '%';
        // Freigabe je Phase: der kleinere Wert aus Box und Stromkreis
        l = d.connected && known(d.limit_box) && known(lim[n - 1]) ? Math.min(d.limit_box, lim[n - 1]) : 0;
        el['tick' + n].style.display = l > 0 ? 'block' : 'none';
        el['tick' + n].style.left = Math.min(100, l / scale * 100) + '%';
        if (l > 0) ticks.push(l);
      }
      text('phases-s', (ticks.length ? 'Strich: freigegebener Strom, ' + amps(Math.max.apply(null, ticks)) + (ticks.length === 1 ? ' auf einer Phase' : '') + '. ' : '') +
        'Skala bis ' + amps(scale) + (d.currents_time ? '. Letzte Strommessung ' + d.currents_time + ' Uhr' : ''));
    }

    function showEnergy(e) {
      var keys = ['day', 'week', 'month', 'year'], i, v;
      for (i = 0; i < 4; i++) {
        v = e ? e[keys[i]] : null;
        value('e-' + keys[i], known(v) ? [num(v, v < 100 ? 1 : 0), 'kWh'] : ['–', '']);
      }
      text('e-note', e && e.since ? 'Gezählt ab ' + e.since + '. Frühere Ladungen konnte die Easee-Cloud noch nicht liefern.' : '');
    }

    // ── Ladeverlauf: Treppenlinie mit Flaeche, Farbe nach Phasenzahl ──
    var hist = null, hours = 6, histAt = 0, histW = 0, cursor = -1, buttons = root.querySelectorAll('[data-hours]');
    try { hours = +window.localStorage.getItem('easeelox-hours') || 6; } catch (e) { hours = 6; }
    if ([1, 6, 12, 24].indexOf(hours) < 0) hours = 6;
    function svg(tag, attr, parent) {
      var n = document.createElementNS('http://www.w3.org/2000/svg', tag), k;
      for (k in attr) if (attr.hasOwnProperty(k)) n.setAttribute(k, attr[k]);
      if (parent) parent.appendChild(n);
      return n;
    }
    function clock(t) { // Uhrzeit des LoxBerry
      var d = new Date((t + hist.tz) * 1000), m = d.getUTCMinutes();
      return d.getUTCHours() + ':' + (m < 10 ? '0' : '') + m;
    }
    function phaseText(p) { return p[2] ? p[2] + '\u2011phasig' : p[1] >= 50 ? 'Phasen unbekannt' : 'lädt nicht'; }
    function phaseClass(p) { return p[2] === 1 ? 'p1' : p[2] > 1 ? 'p3' : 'p0'; }
    function plotBox() { return { l: 30, r: 6, t: 8, h: 160, w: Math.max(200, el['h-plot'].clientWidth) }; }

    function drawHist() {
      var h = hist, b = plotBox(), box = el['h-plot'], pts = h.points, i, j, s, v, p, top = 0, yStep, xStep, gaps = false;
      var iw = b.w - b.l - b.r, x = function (t) { return b.l + (t - h.from) / (h.to - h.from) * iw; };
      histW = b.w;
      for (i = 0; i < pts.length; i++) top = Math.max(top, pts[i][1] / 1000);
      top = top <= 3.9 ? 4 : top <= 7.8 ? 8 : Math.ceil(top / 4 + 0.05) * 4;
      yStep = top <= 4 ? 1 : top <= 8 ? 2 : 4;
      var y = function (kw) { return b.t + b.h - kw / top * b.h; };
      box.innerHTML = '';
      s = svg('svg', { width: b.w, height: b.t + b.h + 22, tabindex: 0, role: 'img', 'aria-label': 'Ladeleistung der letzten ' + (h.hours === 1 ? 'Stunde' : h.hours + ' Stunden') + ': ' + num(h.kwh1, 1) + ' kWh 1-phasig, ' + num(h.kwh3, 1) + ' kWh 3-phasig' }, box);
      // Luecken zuerst, damit das Raster darueber liegt
      function gap(a, z) {
        if (z - a < 2 * h.step + 1) return;
        gaps = true;
        svg('rect', { x: x(a), y: b.t, width: Math.max(1, x(z) - x(a)), height: b.h, 'class': 'gap' }, s);
      }
      p = h.from;
      for (i = 0; i < pts.length; i++) { gap(p, pts[i][0]); p = pts[i][0] + h.step; }
      gap(p, h.to);
      for (v = 0; v <= top; v += yStep) {
        svg('line', { x1: b.l, x2: b.w - b.r, y1: Math.round(y(v)) + 0.5, y2: Math.round(y(v)) + 0.5, 'class': v ? 'grid' : 'axis' }, s);
        svg('text', { x: b.l - 6, y: y(v) + 4, 'text-anchor': 'end' }, s).textContent = v;
      }
      xStep = { 1: 600, 6: 3600, 12: 7200, 24: 14400 }[h.hours];
      if (iw / ((h.to - h.from) / xStep) < 42) xStep = { 1: 900, 6: 7200, 12: 10800, 24: 21600 }[h.hours];
      for (v = Math.ceil((h.from + h.tz) / xStep) * xStep - h.tz; v <= h.to; v += xStep) {
        if (x(v) < b.l + 12 || x(v) > b.w - 16) continue;
        svg('line', { x1: x(v), x2: x(v), y1: b.t + b.h, y2: b.t + b.h + 4, 'class': 'axis' }, s);
        svg('text', { x: x(v), y: b.t + b.h + 18, 'text-anchor': 'middle' }, s).textContent = clock(v);
      }
      // Zusammenhaengende Abschnitte gleicher Phasenzahl
      for (i = 0; i < pts.length; i = j) {
        var line = '', c = phaseClass(pts[i]);
        for (j = i; j < pts.length && phaseClass(pts[j]) === c && (j === i || pts[j][0] - pts[j - 1][0] <= 2 * h.step); j++) {
          line += (j === i ? 'M' : 'L') + x(pts[j][0]).toFixed(1) + ' ' + y(pts[j][1] / 1000).toFixed(1) +
            'L' + x(j + 1 < pts.length && pts[j + 1][0] - pts[j][0] <= 2 * h.step ? pts[j + 1][0] : pts[j][0] + h.step).toFixed(1) + ' ' + y(pts[j][1] / 1000).toFixed(1);
        }
        if (c === 'p0' && pts[i][1] < 50) continue;
        v = x(j < pts.length && pts[j][0] - pts[j - 1][0] <= 2 * h.step ? pts[j][0] : pts[j - 1][0] + h.step).toFixed(1);
        svg('path', { d: line + 'L' + v + ' ' + y(0) + 'L' + x(pts[i][0]).toFixed(1) + ' ' + y(0) + 'Z', 'class': 'fill ' + c }, s);
        svg('path', { d: line, 'class': 'line ' + c }, s);
      }
      svg('line', { y1: b.t, y2: b.t + b.h, 'class': 'cross', visibility: 'hidden' }, s);
      if (!pts.length) svg('text', { x: b.l + iw / 2, y: b.t + b.h / 2, 'text-anchor': 'middle' }, s).textContent = 'Noch keine Werte aufgezeichnet';
      text('h-1', num(h.kwh1, 1) + ' kWh'); text('h-3', num(h.kwh3, 1) + ' kWh');
      el['h-gap'].style.display = gaps ? '' : 'none';
      s.addEventListener('mousemove', function (e) { pick(e.clientX); });
      s.addEventListener('touchstart', function (e) { pick(e.touches[0].clientX); });
      s.addEventListener('touchmove', function (e) { pick(e.touches[0].clientX); });
      s.addEventListener('mouseleave', function () { mark(-1); });
      s.addEventListener('blur', function () { mark(-1); });
      s.addEventListener('keydown', function (e) {
        var d = e.keyCode === 37 ? -1 : e.keyCode === 39 ? 1 : 0;
        if (!d || !pts.length) return;
        e.preventDefault();
        mark(cursor < 0 ? pts.length - 1 : Math.max(0, Math.min(pts.length - 1, cursor + d)));
      });
      function pick(cx) {
        var t = h.from + (cx - s.getBoundingClientRect().left - b.l) / iw * (h.to - h.from) - h.step / 2, n = -1, k;
        for (k = 0; k < pts.length; k++) if (n < 0 || Math.abs(pts[k][0] - t) < Math.abs(pts[n][0] - t)) n = k;
        mark(n >= 0 && Math.abs(pts[n][0] - t) <= 2 * h.step ? n : -1);
      }
      function mark(n) {
        var l = s.querySelector('.cross'), q = pts[n];
        cursor = q ? n : -1;
        l.setAttribute('visibility', q ? 'visible' : 'hidden');
        if (q) { l.setAttribute('x1', x(q[0] + h.step / 2)); l.setAttribute('x2', x(q[0] + h.step / 2)); }
        text('h-read', q ? clock(q[0]) + ' Uhr: ' + num(q[1] / 1000, 2) + ' kW, ' + phaseText(q) : 'Ladeleistung in kW');
      }
      mark(-1);
    }

    function loadHist(force) {
      var now = new Date().getTime(), want = hours, x;
      if (document.hidden || (opt.active && !opt.active())) return;
      if (!force && (now - histAt < 30000 || cursor >= 0)) return;
      histAt = now;
      x = new XMLHttpRequest();
      x.open('GET', opt.url + (opt.url.indexOf('?') < 0 ? '?' : '&') + 'history=' + want + '&_=' + now, true);
      x.timeout = 10000;
      x.onreadystatechange = function () {
        if (x.readyState !== 4) return;
        var d = null;
        try { d = JSON.parse(x.responseText); } catch (e) { d = null; }
        if (want !== hours) return; // inzwischen anderer Zeitraum gewaehlt
        el['h-plot'].style.opacity = '';
        if (x.status === 200 && d && d.ok && d.points) { hist = d; drawHist(); }
        else if (!hist || hist.hours !== want) text('h-read', 'Verlauf gerade nicht abrufbar');
      };
      x.send();
    }
    function setHours(h) {
      hours = h;
      for (var k = 0; k < buttons.length; k++) buttons[k].setAttribute('aria-pressed', +buttons[k].getAttribute('data-hours') === h ? 'true' : 'false');
      if (hist) el['h-plot'].style.opacity = '.5';
      loadHist(true);
    }
    for (i = 0; i < buttons.length; i++) buttons[i].addEventListener('click', function () {
      var h = +this.getAttribute('data-hours');
      try { window.localStorage.setItem('easeelox-hours', h); } catch (e) { /* privat */ }
      setHours(h);
    });
    window.addEventListener('resize', function () { if (hist && el['h-plot'].clientWidth && plotBox().w !== histW) drawHist(); });

    function showPlan(d) {
      var p = d.plan, target = d.mode_no === 5, big = '', line = '', small = '', due = known(p.in_min) && p.in_min <= 0;
      var goal = p.soc ? 'Ziel ' + p.soc + '\u00a0% bis ' + p.at + ' Uhr' : '';
      if (known(d.car_soc) && goal) goal += ', Fahrzeug jetzt ' + num(d.car_soc, 0) + '\u00a0%';
      text('plan-k', 'Zielladung: voraussichtlicher Start');
      if (p.state === 'planned') {
        big = p.start + ' Uhr';
        line = goal;
        if (!due) small = 'in ' + duration(p.in_min) + ', mit voller Leistung. Mit PV-Überschuss lädt es auch vorher.';
        if (!target) small = 'Gilt nur im Modus Zielladung. Gerade gewählt: ' + (d.mode || '–') + '.';
        else if (d.connected === false) {
          if (due) big = 'sofort';
          small = due ? 'sobald das Fahrzeug angesteckt ist, mit voller Leistung.' : 'mit voller Leistung, wenn das Fahrzeug bis dahin angesteckt ist.';
        } else if (!d.allowed) small = 'Loxone erlaubt das Laden gerade nicht (Stopp).';
      } else if (p.state === 'running') {
        text('plan-k', 'Zielladung');
        big = !d.allowed ? 'gestoppt' : d.status_code === 2 || d.status_code === 3 ? 'Volle Leistung läuft' : 'Volle Leistung freigegeben';
        line = goal;
        small = d.allowed ? '' : 'Loxone erlaubt das Laden gerade nicht (Stopp).';
      } else if (p.state === 'reached') {
        text('plan-k', 'Zielladung');
        big = 'Ziel erreicht';
        line = goal;
        small = 'Kein Start aus dem Netz nötig.' + (target ? ' Weiter nur mit PV-Überschuss.' : '');
      } else if (p.state === 'no_soc') {
        text('plan-k', 'Zielladung');
        big = 'Start nicht berechenbar';
        line = goal;
        small = 'Der Ladestand des Fahrzeugs fehlt.' + (target ? ' Es lädt mit Mindeststrom plus Überschuss.' : '');
      } else if (p.state === 'none') {
        text('plan-k', 'Zielladung');
        big = 'Kein Ziel aktiv';
        line = 'Im Loxone-Wecker ist kein Eintrag eingeschaltet.';
      } else {
        text('plan-k', 'Zielladung');
        big = '–';
        line = p.state === 'off' ? 'Der Regler ist aus.' : 'Noch keine Prognose vom Dienst.';
      }
      text('plan', big); text('plan-l', line); text('plan-s', small);
    }

    function showControl(d) {
      var big, sent = d.sent, s = [];
      text('ctl-k', 'Regelung' + (d.control === 'dry' ? ' (Trockenlauf, sendet nichts an die Wallbox)' : ''));
      if (d.control === 'off') big = 'aus';
      else if (d.connected === false) big = 'wartet auf Fahrzeug';
      else if (d.charge) big = 'Laden mit ' + amps(d.target_a) + ', ' + d.target_phases + '\u2011phasig';
      else big = 'Pause';
      text('ctl', big);
      text('ctl-l', d.reason && d.control !== 'off' && d.connected !== false ? d.reason : '');
      if (sent && sent.time) s.push((d.control === 'dry' ? 'Würde gesendet haben ' : 'Zuletzt gesendet ') + (sent.a === 0 ? '0 A (Pause)' : amps(sent.a)) + ' um ' + sent.time + (sent.failed ? ', mit Fehler' : ''));
      if (known(d.switches)) s.push('Phasenwechsel heute: ' + d.switches);
      text('ctl-s', s.join('. '));
    }

    function render(d) {
      var w = d.grid_w, b = d.battery_w, charging = d.status_code === 2 || d.status_code === 3;
      text('mode', d.mode || '–');
      text('time', 'Stand ' + d.time);
      text('status', d.status ? d.status.charAt(0).toUpperCase() + d.status.slice(1) : '–');
      dot('dot', d.status_code === 9 ? 'imp' : charging ? 'wb' : '');
      value('power', known(d.power_w) ? [num(d.power_w / 1000, 2), 'kW'] : ['–', '']);
      text('power-s', known(d.power_w) ? (charging && d.phases ? 'Ladeleistung, ' + d.phases + '\u2011phasig' : 'Ladeleistung') : '');
      showPhases(d); showPlan(d); showControl(d); showEnergy(d.energy);

      value('grid', power(known(w) ? Math.abs(w) : w));
      text('grid-s', !known(w) ? 'kein aktueller Wert' : Math.abs(w) < 10 ? 'ausgeglichen' : w > 0 ? 'Bezug' : 'Einspeisung');
      dot('grid-d', !known(w) || Math.abs(w) < 10 ? '' : w > 0 ? 'imp' : 'exp');
      value('surplus', power(d.surplus_w));
      text('surplus-s', !known(d.surplus_w) ? 'kein gültiger Wert' : d.test_surplus ? 'Testüberschuss' : d.surplus_held ? 'letzter Wert' : 'für die Wallbox');
      dot('surplus-d', d.surplus_w > 0 ? 'pv' : '');
      value('bat', known(d.battery_soc) ? [num(d.battery_soc, 0), '%'] : ['–', '']);
      text('bat-s', !known(b) ? '' : Math.abs(b) < 10 ? 'in Ruhe' : (b > 0 ? 'lädt ' : 'entlädt ') + power(Math.abs(b)).join(' '));
      dot('bat-d', known(b) && Math.abs(b) >= 10 ? 'bat' : '');
      value('car', known(d.car_soc) ? [num(d.car_soc, 0), '%'] : ['–', '']);
      text('car-s', d.connected === null ? '' : d.connected ? 'angesteckt' : 'nicht angesteckt');
      dot('car-d', d.connected ? 'wb' : '');
      value('session', known(d.session_kwh) ? [num(d.session_kwh, 1), 'kWh'] : ['–', '']);
      text('session-s', known(d.session_pv) ? 'davon ca. ' + num(d.session_pv, 0) + ' % PV' : '');

      if (d.age > STALE_S) stale(true, 'Seit ' + duration(Math.max(1, Math.round(d.age / 60))) + ' keine neuen Werte vom Dienst Easee-Lox.');
      else {
        stale(false);
        alertText(d.warning ? 'Fahrzeug ' + d.warning : !d.cloud ? 'Keine Verbindung zur Easee-Cloud. Die Werte der Wallbox können veraltet sein.' : '');
      }
    }

    function failed(why) { if (!lastOk || new Date().getTime() - lastOk > 20000 || wasStale) stale(true, why); }
    function poll() {
      if (busy || document.hidden || (opt.active && !opt.active())) return;
      busy = true;
      var x = new XMLHttpRequest();
      x.open('GET', opt.url + (opt.url.indexOf('?') < 0 ? '?' : '&') + '_=' + new Date().getTime(), true);
      x.timeout = 10000;
      x.onreadystatechange = function () {
        if (x.readyState !== 4) return;
        busy = false;
        var d = null;
        try { d = JSON.parse(x.responseText); } catch (e) { d = null; }
        if (x.status === 200 && d && d.ok) { lastOk = new Date().getTime(); render(d); }
        else if (d && d.disabled) stale(true, 'Das Dashboard ohne Anmeldung wurde ausgeschaltet.');
        else if (x.status === 401) stale(true, 'Die Anmeldung ist abgelaufen. Bitte die Seite neu laden.');
        else if (x.status === 200 && d) stale(true, 'Der Dienst Easee-Lox liefert noch keine Werte.');
        else failed('Keine Verbindung zum LoxBerry. Neuer Versuch läuft.');
      };
      x.send();
    }
    // Mit Anmeldung: iOS fragt das LoxBerry-Login nur in Safari ab, nicht in
    // einer Web-App vom Home-Bildschirm.
    if (opt.login && /iPhone|iPad|iPod/.test(navigator.userAgent)) {
      text('note', 'Für den Home-Bildschirm: beim Hinzufügen „Als Web-App öffnen“ ausschalten. Dann öffnet sich die Seite in Safari und die LoxBerry-Anmeldung funktioniert.');
      el.note.style.display = 'block';
    }
    function both() { poll(); loadHist(false); }
    setHours(hours);
    poll();
    setInterval(both, POLL_MS);
    document.addEventListener('visibilitychange', both);
    return { poll: both };
  }
  return { init: init };
})();
