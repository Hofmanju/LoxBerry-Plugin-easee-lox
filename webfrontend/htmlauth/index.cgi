#!/usr/bin/perl
# Easee-Lox Weboberflaeche - eine Single-Page-App. Optik und Grundaufbau aus
# EaseeMQTT v0.1.12 (MIT, Sascha Ludwig), Seiten Uebersicht, Quellen,
# Regelung, Loxone-Import und Protokoll neu.
use LoxBerry::System;
use LoxBerry::Web;
use CGI;
use strict;
use warnings;

my $cgi = CGI->new;
# lbheader() sendet den HTTP-Header selbst; $htmlhead landet im <head>.
our $htmlhead = '<link rel="icon" type="image/x-icon" href="favicon.ico">';
LoxBerry::Web::lbheader("Easee-Lox");
print <<'HTML';
<style>
.el-app {
  --bg:      var(--lb-bg, #f7f7f7);
  --surface: var(--lb-card-bg, #fff);
  --surf2:   var(--lb-input-bg, #f5f5f5);
  --brd:     var(--lb-border-color, #e5e5e5);
  --txt:     var(--lb-text, #171717);
  --txt2:    var(--lb-text-muted, #737373);
  --acc:     var(--lb-primary, #6dac20);
  --warn:    var(--lb-warning, #ca8a04);
  --danger:  var(--lb-danger, #dc2626);
  --radius:  var(--lb-radius, 12px);
  color: var(--txt); font: 14px/1.5 system-ui, sans-serif;
}
.el-app, .el-app * { box-sizing: border-box; margin: 0; padding: 0; }

.el-app .shell { display: flex; min-height: 640px; background: var(--bg); border-radius: var(--radius); overflow: hidden; border: 1px solid var(--brd); }
.el-app .sidebar { width: 220px; background: var(--surface); border-right: 1px solid var(--brd); display: flex; flex-direction: column; flex-shrink: 0; }
.el-app .sidebar-logo { padding: 20px 18px 12px; font-size: 17px; font-weight: 700; color: var(--acc); letter-spacing: -.3px; border-bottom: 1px solid var(--brd); }
.el-app .sidebar-logo span { color: var(--txt2); font-weight: 400; font-size: 12px; display: block; margin-top: 2px; }
.el-app .nav { flex: 1; padding: 8px 0; }
.el-app .nav-item { display: flex; align-items: center; gap: 10px; padding: 10px 18px; cursor: pointer; color: var(--txt2); border-left: 3px solid transparent; transition: all .15s; }
.el-app .nav-item:hover { color: var(--txt); background: var(--surf2); }
.el-app .nav-item.active { color: var(--acc); border-left-color: var(--acc); background: rgba(102,205,0,.07); }
.el-app .main { flex: 1; overflow: hidden; padding: 28px; min-height: 0; display: flex; flex-direction: column; }

.el-app .page { display: none; }
.el-app .page.active { display: flex; flex-direction: column; flex: 1; min-height: 0; overflow-y: auto; }
.el-app h2 { font-size: 18px; font-weight: 600; margin-bottom: 20px; }
.el-app h3 { font-size: 14px; font-weight: 600; margin-bottom: 14px; color: var(--txt2); text-transform: uppercase; letter-spacing: .5px; }
.el-app .card { background: var(--surface); border: 1px solid var(--brd); border-radius: var(--radius); padding: 20px; margin-bottom: 16px; }
.el-app .card-title { font-size: 15px; font-weight: 600; margin-bottom: 16px; }
.el-app .card-title-row { display: flex; align-items: center; justify-content: space-between; margin-bottom: 16px; }
.el-app .card-title-row .card-title { margin-bottom: 0; }
.el-app .card-toggle { cursor: pointer; color: var(--txt2); font-size: 12px; user-select: none; }
.el-app .card-toggle:hover { color: var(--txt); }
.el-app .log-hidden { display: none; }
.el-app .hint { font-size: 12px; color: var(--txt2); margin-top: 6px; }

.el-app select {
  background-color: var(--surf2) !important;
  background-image: url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='12' height='12' viewBox='0 0 12 12'%3E%3Cpath fill='%23888' d='M6 8L1 3h10z'/%3E%3C/svg%3E");
  background-repeat: no-repeat; background-position: right 12px center;
  appearance: none; -webkit-appearance: none; -moz-appearance: none;
  border: 1px solid var(--brd) !important; border-radius: 8px; padding: 9px 32px 9px 12px;
  color: var(--txt) !important; font-size: 14px; outline: none; cursor: pointer;
}
.el-app select:focus { border-color: var(--acc) !important; box-shadow: 0 0 0 3px rgba(102,205,0,.15); }
.el-app select option { background: var(--surf2) !important; color: var(--txt) !important; }
.el-app input[type=text], .el-app input[type=number], .el-app input[type=password] {
  background: var(--surf2); border: 1px solid var(--brd); border-radius: 8px; padding: 9px 12px; color: var(--txt); font-size: 14px; outline: none;
}
.el-app input:focus { border-color: var(--acc); }
/* Eigener div-basierter Toggle statt <input type=checkbox> - siehe KNXtoLOX
   für die Begründung (jQuery Mobile "verbessert" native Checkboxen trotz
   data-enhance="false"/data-role="none" nachweislich weiterhin). */
.el-app .toggle {
  width: 36px; height: 20px; min-width: 36px; flex-shrink: 0;
  border-radius: 10px; background: var(--surf2); border: 1px solid var(--brd);
  position: relative; cursor: pointer; transition: background .15s, border-color .15s;
}
.el-app .toggle::after {
  content: ''; position: absolute; top: 1px; left: 1px;
  width: 16px; height: 16px; border-radius: 50%; background: var(--txt2);
  transition: transform .15s, background .15s;
}
.el-app .toggle[data-checked="true"] { background: var(--acc); border-color: var(--acc); }
.el-app .toggle[data-checked="true"]::after { transform: translateX(16px); background: #000; }
.el-app .checkfield label { flex: 1; cursor: pointer; }

.el-app .field { margin-bottom: 14px; }
.el-app .field label { display: block; font-size: 12px; color: var(--txt2); margin-bottom: 5px; }
.el-app .field input, .el-app .field select { width: 100%; }
.el-app .row { display: flex; gap: 12px; }
.el-app .row .field { flex: 1; }
.el-app .checkfield { display: flex; align-items: center; gap: 8px; margin-bottom: 14px; }

.el-app .btn { display: inline-flex; align-items: center; gap: 7px; padding: 9px 16px; border-radius: 8px; border: none; cursor: pointer; font-size: 14px; font-weight: 500; transition: opacity .15s; }
.el-app .btn:hover { opacity: .85; }
.el-app .btn-primary { background: var(--acc); color: #000; }
.el-app .btn-secondary { background: var(--surf2); color: var(--txt); border: 1px solid var(--brd); }
.el-app .btn-danger { background: var(--danger); color: #fff; }
.el-app .btn-sm { padding: 6px 12px; font-size: 13px; }
.el-app .btn-group { display: flex; gap: 10px; margin-top: 18px; margin-bottom: 20px; flex-wrap: wrap; }

.el-app table.ga-table { width: 100%; border-collapse: collapse; font-size: 13px; }
/* Sticky-Header braucht einen wirklich deckenden Hintergrund, sonst
   scheint der scrollende Inhalt durch (var(--surface) loest bei LoxBerrys
   Theme auf einen leicht transparenten Wert auf - gleicher Grund wie beim
   Modal oben, deshalb hier ebenfalls feste Literalfarbe statt Variable). */
.el-app table.ga-table th { text-align: left; color: var(--txt2); font-weight: 600; padding: 6px 8px; border-bottom: 1px solid var(--brd); font-size: 11px; text-transform: uppercase; letter-spacing: .3px; position: sticky; top: 0; background: #1c1c20 !important; z-index: 1; }
.el-app table.ga-table td { padding: 5px 8px; border-bottom: 1px solid var(--brd); color: var(--txt) !important; }
.el-app table.ga-table input, .el-app table.ga-table select { width: 100%; padding: 6px 8px; font-size: 13px; }
.el-app table.ga-table .ga-del { cursor: pointer; color: var(--danger); font-size: 16px; }
.el-app table.ga-table td.mono { font-variant-numeric: tabular-nums; color: var(--txt2) !important; white-space: nowrap; }
.el-app .mono { font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; }

.el-app .badge { font-size: 11px; padding: 3px 8px; border-radius: 20px; background: var(--surf2); color: var(--txt2); border: 1px solid var(--brd); }
.el-app .status-bar { display: flex; align-items: center; gap: 8px; padding: 10px 14px; background: var(--surf2); border-radius: 8px; margin-bottom: 16px; font-size: 13px; }
.el-app .status-dot { width: 8px; height: 8px; border-radius: 50%; background: var(--txt2); flex-shrink: 0; }
.el-app .status-dot.ok { background: var(--acc); }
.el-app .status-dot.err { background: var(--danger); }
.el-app pre.log { background: #111; color: #0f0; padding: 12px; border-radius: 8px; overflow: auto; max-height: 45vh; font-size: 12px; }
.el-app .toast { position: fixed; bottom: 24px; right: 24px; background: var(--surf2); border: 1px solid var(--brd); border-radius: 10px; padding: 12px 18px; font-size: 13px; box-shadow: 0 4px 20px rgba(0,0,0,.5); transform: translateY(80px); opacity: 0; transition: all .25s; z-index: 999; }
.el-app .toast.show { transform: translateY(0); opacity: 1; }
.el-app .toast.ok  { border-color: var(--acc); }
.el-app .toast.err { border-color: var(--danger); }
.el-app .divider { border: none; border-top: 1px solid var(--brd); margin: 20px 0; }

/* Ladegeräte-Picker-Modal (Easee-Konto -> gefundene Charger auswählen) */
.el-app .modal-backdrop { display: none; position: fixed; inset: 0; background: rgba(0,0,0,.75); z-index: 1000; align-items: center; justify-content: center; }
.el-app .modal-backdrop.show { display: flex; }
/* Fest verdrahtete Farben statt var(--surface)/var(--txt)+!important: der
   erste Versuch (2026-09-07) änderte nichts, weil !important zwar die
   Kaskade gewinnt, aber NICHT ändert, worauf die Variable selbst auflöst -
   wenn LoxBerrys eigenes --lb-card-bg leicht transparent oder --lb-text zu
   nah an --lb-card-bg ist, benutzt "background: var(--surface) !important"
   am Ende trotzdem exakt denselben (durchscheinenden/kontrastarmen) Wert.
   Deshalb hier bewusst KEINE Variable mehr für Hintergrund/Text im Modal -
   garantiert deckende, garantiert kontrastreiche Literalfarben, unabhängig
   davon was LoxBerrys Theme für --lb-card-bg/--lb-text tatsächlich liefert
   (gleiches Prinzip wie pre.log weiter oben, das aus genau diesem Grund auch
   schon feste Farben statt Variablen nutzt). */
.el-app .modal {
  background: #1c1c20 !important;
  box-shadow: 0 12px 48px rgba(0,0,0,.7);
  border: 1px solid #3a3a40; border-radius: var(--radius); width: 480px; max-width: 92vw; max-height: 80vh; display: flex; flex-direction: column; padding: 20px;
}
.el-app .modal .card-title { color: #f2f2f2 !important; }
.el-app .modal-list { overflow-y: auto; flex: 1; margin-top: 10px; display: flex; flex-direction: column; gap: 2px; }
.el-app .modal-item { padding: 8px 10px; border-radius: 6px; cursor: pointer; display: flex; justify-content: space-between; align-items: center; }
.el-app .modal-item:hover { background: #2a2a30; }
.el-app .modal-item .name { font-weight: 500; color: #f2f2f2 !important; }
.el-app .modal-item .meta { font-size: 11px; color: #9a9aa2 !important; }


@media (max-width: 680px) {
  .el-app .shell { flex-direction: column; min-height: 0; overflow: visible; border-radius: 0; border: none; }
  .el-app .sidebar { width: 100%; flex-direction: row; flex-shrink: 0; border-right: none; border-bottom: 1px solid var(--brd); }
  .el-app .sidebar-logo { display: none; }
  .el-app .nav { flex-direction: row; padding: 0; overflow-x: auto; }
  .el-app .nav-item { flex-direction: column; gap: 3px; padding: 10px 14px; font-size: 11px; white-space: nowrap; border-left: none; border-bottom: 3px solid transparent; min-height: 52px; justify-content: center; align-items: center; }
  .el-app .nav-item.active { border-left-color: transparent; border-bottom-color: var(--acc); }
  .el-app .main { padding: 16px; overflow-y: visible; display: block; }
  .el-app .row { flex-direction: column; gap: 0; }
  .el-app .toast { left: 12px; right: 12px; bottom: 12px; }
}

/* ── Easee-Lox Ergänzungen ─────────────────────────────────────────── */
.el-app .nav-item .dirty-dot { display: none; width: 8px; height: 8px; border-radius: 50%; background: var(--warn); margin-left: auto; }
.el-app .nav-item.dirty .dirty-dot { display: inline-block; }
.el-app .dirty-bar { display: none; align-items: center; justify-content: space-between; gap: 12px; padding: 10px 14px; margin-bottom: 16px; border-radius: 8px; border: 1px solid var(--warn); background: rgba(202,138,4,.12); font-size: 13px; }
.el-app .page.dirty .dirty-bar { display: flex; }
.el-app .field.changed input, .el-app .field.changed select { border-color: var(--warn) !important; }
.el-app .tiles { display: grid; grid-template-columns: repeat(auto-fill, minmax(170px, 1fr)); gap: 12px; }
.el-app .tile { background: var(--surf2); border: 1px solid var(--brd); border-radius: 10px; padding: 12px 14px; }
.el-app .tile .k { font-size: 11px; color: var(--txt2); text-transform: uppercase; letter-spacing: .4px; }
.el-app .tile .v { font-size: 22px; font-weight: 600; margin-top: 2px; font-variant-numeric: tabular-nums; }
.el-app .tile .s { font-size: 12px; color: var(--txt2); margin-top: 2px; }
.el-app .modes { display: grid; grid-template-columns: repeat(auto-fill, minmax(150px, 1fr)); gap: 10px; }
.el-app .mode-btn { padding: 14px 12px; border-radius: 10px; border: 1px solid var(--brd); background: var(--surf2); color: var(--txt); cursor: pointer; text-align: left; font-size: 14px; }
.el-app .mode-btn .n { font-size: 11px; color: var(--txt2); display: block; }
.el-app .mode-btn.active { border-color: var(--acc); background: rgba(102,205,0,.12); font-weight: 600; }
.el-app .src-val { font-size: 12px; margin-top: 4px; }
.el-app .src-val.ok { color: var(--acc); }
.el-app .src-val.err { color: var(--danger); }
.el-app .src-val.old { color: var(--warn); }
.el-app input[type=range] { width: 100%; accent-color: var(--acc); }
.el-app .notice.ok { border-color: var(--acc); }
.el-app .notice { padding: 10px 14px; border-radius: 8px; border: 1px solid var(--brd); background: var(--surf2); font-size: 13px; margin-bottom: 16px; }
.el-app .notice.warn { border-color: var(--warn); }
.el-app .inline { display: flex; gap: 8px; align-items: center; }
.el-app .inline input { flex: 1 1 auto !important; min-width: 0 !important; width: auto !important; }
.el-app .inline > button, .el-app .inline > .ui-btn { flex: 0 0 auto !important; width: auto !important; margin: 0 !important; display: inline-flex !important; }
.el-app .inline > .ui-input-text { flex: 1 1 auto !important; margin: 0 !important; }
.el-app .range-scale { display: flex; justify-content: space-between; font-size: 12px; color: var(--txt2, #888); margin-top: 2px; }
.el-app .modal { width: 720px; }
.el-app #loxone-state-tbody td:nth-child(2), .el-app #loxone-cmd-tbody td:nth-child(2) { width: 42%; }
.el-app .modal input[type=text] { background: #2a2a30; color: #f2f2f2; border: 1px solid #3a3a40; }
.el-app .modal-item .meta { max-width: 50%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-family: ui-monospace, monospace; }
</style>

<div class="el-app" data-enhance="false">
<div class="shell">

<aside class="sidebar">
  <div class="sidebar-logo">Easee-Lox<span>Wallbox-Regelung für Loxone</span></div>
  <nav class="nav">
    <div class="nav-item active" data-page="overview">Übersicht<span class="dirty-dot"></span></div>
    <div class="nav-item" data-page="account">Konto<span class="dirty-dot"></span></div>
    <div class="nav-item" data-page="sources">Quellen<span class="dirty-dot"></span></div>
    <div class="nav-item" data-page="control">Regelung<span class="dirty-dot"></span></div>
    <div class="nav-item" data-page="loxone">Loxone-Import<span class="dirty-dot"></span></div>
    <div class="nav-item" data-page="log">Protokoll<span class="dirty-dot"></span></div>
  </nav>
</aside>

<main class="main">

  <!-- ── Übersicht ─────────────────────────────────────────────── -->
  <section id="page-overview" class="page active">
    <h2>Übersicht</h2>
    <div class="notice warn" id="setup-notice" style="display:none"></div>
    <div class="notice" id="control-notice">Regler …</div>
    <div class="card">
      <div class="status-bar"><span class="status-dot" id="dot-svc"></span><span id="txt-svc">Dienst ...</span></div>
      <div class="status-bar"><span class="status-dot" id="dot-easee"></span><span id="txt-easee">Easee ...</span></div>
      <div class="status-bar" style="margin-bottom:0"><span class="status-dot" id="dot-mqtt"></span><span id="txt-mqtt">MQTT ...</span></div>
    </div>

    <div class="card">
      <div class="card-title">Lademodus</div>
      <div class="modes" id="mode-buttons"></div>
      <div class="hint">Wirkt wie die Auswahl in Loxone (Topic <span class="mono" id="mode-topic">easeelox/set/mode</span>). Der zuletzt gewählte Modus bleibt über einen Neustart erhalten.</div>
    </div>

    <div class="card">
      <div class="card-title">Regler <span class="hint" id="reg-mode" style="font-weight:400"></span></div>
      <div class="tiles">
        <div class="tile"><div class="k" id="reg-k-target">Entscheidung</div><div class="v" id="reg-target">–</div><div class="s" id="reg-reason"></div></div>
        <div class="tile"><div class="k" id="reg-k-sent">Zuletzt gesendet</div><div class="v" id="reg-sent">–</div><div class="s" id="reg-sent-s"></div></div>
        <div class="tile"><div class="k">Phasenwechsel heute</div><div class="v" id="reg-switches">–</div><div class="s" id="reg-switches-s"></div></div>
      </div>
      <div class="hint">Jede Entscheidung steht mit Uhrzeit auf der Seite Protokoll.</div>
    </div>

    <div class="card">
      <div class="card-title">Live-Werte</div>
      <div class="tiles">
        <div class="tile"><div class="k">Status</div><div class="v" id="t-status">–</div><div class="s" id="t-opmode"></div></div>
        <div class="tile"><div class="k">Ladeleistung</div><div class="v" id="t-power">–</div><div class="s" id="t-current"></div></div>
        <div class="tile"><div class="k">Phasen</div><div class="v" id="t-phases">–</div><div class="s" id="t-phases-s"></div></div>
        <div class="tile"><div class="k">Überschuss Ø</div><div class="v" id="t-surplus">–</div><div class="s" id="t-surplus-s"></div></div>
        <div class="tile"><div class="k">Netz</div><div class="v" id="t-grid">–</div><div class="s">+ Bezug / − Einspeisung</div></div>
        <div class="tile"><div class="k">Batterie (BYD)</div><div class="v" id="t-bat">–</div><div class="s" id="t-bat-s"></div></div>
        <div class="tile"><div class="k">Auto-SoC</div><div class="v" id="t-car">–</div><div class="s" id="t-car-s"></div></div>
        <div class="tile"><div class="k">Diese Ladung</div><div class="v" id="t-session">–</div><div class="s" id="t-pv"></div></div>
        <div class="tile"><div class="k">Zählerstand Box</div><div class="v" id="t-total">–</div><div class="s" id="t-lastobs"></div></div>
      </div>
    </div>

    <div class="card">
      <div class="card-title">Vorgaben (wie aus Loxone)</div>
      <div class="hint" style="margin-bottom:14px">Diese Werte setzt später Loxone über <span class="mono">easeelox/set/...</span>. Auswahl ändern genügt: der Wert gilt sofort, ohne Speichern.</div>
      <div class="row">
        <div class="field"><label>Mindeststrom für „Min. Ladeleistung“ (A)</label>
          <select id="set-min_current" class="amp-select" data-role="none" onchange="sendSet('min_current')"></select></div>
        <div class="field"><label>Strom für „Manuell“ (A)</label>
          <select id="set-manual_current" class="amp-select" data-role="none" onchange="sendSet('manual_current')"></select></div>
        <div class="field"><label>Phasen</label>
          <select id="set-phases" data-role="none" onchange="sendSet('phases')"><option value="0">automatisch</option><option value="1">fest 1-phasig</option><option value="3">fest 3-phasig</option></select></div>
      </div>
      <div class="checkfield"><div class="toggle" id="set-battery_priority" onclick="toggleBatteryPriority()"></div><label onclick="toggleBatteryPriority()">Batterievorrang (BYD lädt zuerst bis zur Schwelle)</label></div>
      <div class="field"><label>SoC-Schwelle Batterie: <strong id="set-threshold-label">90 %</strong></label>
        <input type="range" id="set-battery_soc_threshold" min="80" max="100" step="1" data-role="none"
          oninput="document.getElementById('set-threshold-label').textContent=this.value+' %'" onchange="sendSet('battery_soc_threshold')">
        <div class="range-scale"><span>80 %</span><span>90 %</span><span>100 %</span></div></div>
      <div class="row">
        <div class="field"><label>Akku-Zuschuss ab SoC (%)</label>
          <input type="number" id="set-battery_boost_soc" min="50" max="100" step="1" data-role="none" onchange="sendSet('battery_boost_soc')"></div>
        <div class="field"><label>Spielraum über Loxone-Empfehlung (W)</label>
          <input type="number" id="set-tolerance_w" min="0" max="2000" step="50" data-role="none" onchange="sendSet('tolerance_w')"></div>
        <div class="field"><label>Max. Akku-Zuschuss (W, 0 = aus)</label>
          <input type="number" id="set-battery_boost_w" min="0" max="3000" step="50" data-role="none" onchange="sendSet('battery_boost_w')"></div>
      </div>
      <div class="hint" id="boost-hint">Ab dieser Schwelle rundet die Regelung auf die nächste Ampere-Stufe auf, wenn dafür höchstens der Zuschuss fehlt. Den Rest liefert der Heimspeicher statt Einspeisung. Aus wieder unter Schwelle minus Hysterese.</div>
    </div>
  </section>

  <!-- ── Konto ─────────────────────────────────────────────────── -->
  <section id="page-account" class="page">
    <h2>Konto</h2>
    <div class="dirty-bar"><span>Ungespeicherte Änderungen auf dieser Seite</span><button data-role="none" class="btn btn-primary btn-sm" onclick="saveConfig()">Jetzt speichern</button></div>
    <div class="card">
      <div class="card-title">Easee-Konto</div>
      <div class="row">
        <div class="field"><label>Benutzername (E-Mail oder Telefon mit Landesvorwahl)</label><input type="text" id="easee_username" data-path="easee.username" data-role="none" autocomplete="username"></div>
        <div class="field"><label>Passwort</label><input type="password" id="easee_password" data-path="easee.password" data-role="none" autocomplete="current-password"></div>
      </div>
      <div class="btn-group" style="margin-top:4px">
        <button data-role="none" class="btn btn-primary" onclick="testEasee()">Verbindung testen und speichern</button>
      </div>
      <div class="hint" id="easee-test-status"></div>
      <div class="hint">Ein erfolgreicher Test speichert die Zugangsdaten sofort. Hat das Konto genau eine Wallbox, wird sie direkt übernommen.</div>
    </div>

    <div class="card">
      <div class="card-title">Wallbox</div>
      <div class="row">
        <div class="field"><label>Charger-ID</label><input type="text" id="charger_id" data-path="easee.charger_id" data-role="none" placeholder="z. B. EH123456"></div>
        <div class="field"><label>Bezeichnung</label><input type="text" id="charger_name" data-path="easee.charger_name" data-role="none"></div>
      </div>
      <div class="field" id="charger-pick-field" style="display:none"><label>Wallboxen im Konto</label>
        <select id="charger-pick" data-role="none" onchange="pickCharger()"></select></div>
    </div>

    <div class="card">
      <div class="card-title">MQTT-Broker</div>
      <div class="checkfield"><div class="toggle" id="use_local_broker" data-path="mqtt.use_local_broker" onclick="toggleCfg('use_local_broker')"></div><label onclick="toggleCfg('use_local_broker')">Lokalen LoxBerry-Broker verwenden</label></div>
      <div class="status-bar" id="local-broker-bar"><span class="status-dot ok"></span><span id="local-broker-info">...</span></div>
      <div id="external-broker-fields">
        <div class="row">
          <div class="field"><label>Broker-Host</label><input type="text" data-path="mqtt.host" data-role="none" placeholder="192.168.1.10"></div>
          <div class="field"><label>Port</label><input type="number" data-path="mqtt.port" data-role="none" placeholder="1883"></div>
        </div>
        <div class="row">
          <div class="field"><label>Benutzername</label><input type="text" data-path="mqtt.username" data-role="none"></div>
          <div class="field"><label>Passwort</label><input type="password" id="mqtt_password" data-path="mqtt.password" data-role="none"></div>
        </div>
      </div>
      <div class="row">
        <div class="field"><label>Topic-Präfix</label><input type="text" id="topic_prefix" data-path="mqtt.topic_prefix" data-role="none" placeholder="easeelox/"></div>
        <div class="field"><label>MQTT-Client-ID</label><input type="text" data-path="mqtt.client_id" data-role="none" placeholder="easeelox"></div>
      </div>
      <div class="checkfield"><div class="toggle" id="publish_raw" data-path="mqtt.publish_raw" onclick="toggleCfg('publish_raw')"></div><label onclick="toggleCfg('publish_raw')">Easee-Rohwerte zusätzlich unter <span class="mono">&lt;Präfix&gt;raw/</span> senden</label></div>
    </div>
    <div class="btn-group"><button data-role="none" class="btn btn-primary" onclick="saveConfig()">Speichern</button></div>
  </section>

  <!-- ── Quellen ───────────────────────────────────────────────── -->
  <section id="page-sources" class="page">
    <h2>Quellen</h2>
    <div class="dirty-bar"><span>Ungespeicherte Änderungen auf dieser Seite</span><button data-role="none" class="btn btn-primary btn-sm" onclick="saveConfig()">Jetzt speichern</button></div>
    <div class="card">
      <div class="card-title">Überschuss</div>
      <div class="field" style="max-width:520px"><label>Woher kommt der Überschuss?</label>
        <select data-path="sources.surplus_mode" id="surplus_mode" data-role="none" onchange="applySourceVisibility()">
          <option value="grid">Selbst berechnen aus Netzleistung (empfohlen)</option>
          <option value="loxone">Loxone schickt den fertigen Überschuss (in/surplus_w)</option>
          <option value="recommend">Empfehlung des Loxone-Energiemanagers + Spielraum (in/recommend_kw)</option>
        </select></div>
      <div class="hint">verfügbar = −Netzleistung + Ladeleistung Wallbox + Batterieanteil − Reserve. Gemittelt über die Zeit von der Seite Regelung.</div>
      <div class="field" style="max-width:260px; margin-top:14px"><label>Wert gilt als ausgefallen nach (s)</label><input type="number" data-path="sources.stale_after_s" data-role="none" min="10"></div>
    </div>
    <div id="source-cards"></div>
    <div class="card">
      <div class="card-title">Auto-SoC (Skoda)</div>
      <div class="field" style="max-width:520px"><label>Quelle</label>
        <select data-path="sources.car_soc_mode" id="car_soc_mode" data-role="none" onchange="applySourceVisibility()">
          <option value="loxone">Loxone schickt den SoC (in/car_soc)</option>
          <option value="topic">Eigenes MQTT-Topic</option>
          <option value="none">Kein Auto-SoC</option>
        </select></div>
      <div id="car-soc-loxone" class="hint">Loxone sendet den SoC in % auf <span class="mono" id="car-soc-topic">easeelox/in/car_soc</span>.</div>
      <div class="src-val" id="val-car_soc_loxone"></div>
    </div>
    <div class="btn-group"><button data-role="none" class="btn btn-primary" onclick="saveConfig()">Speichern</button></div>
  </section>

  <!-- ── Regelung ──────────────────────────────────────────────── -->
  <section id="page-control" class="page">
    <h2>Regelung</h2>
    <div class="dirty-bar"><span>Ungespeicherte Änderungen auf dieser Seite</span><button data-role="none" class="btn btn-primary btn-sm" onclick="saveConfig()">Jetzt speichern</button></div>
    <div class="card">
      <div class="card-title">Betriebsart des Reglers</div>
      <div class="field" style="max-width:520px"><label>Regler</label>
        <select data-path="control.mode" data-role="none">
          <option value="dry">Trockenlauf: rechnet und protokolliert, sendet nichts an die Wallbox</option>
          <option value="live">Aktiv: steuert die Wallbox (Ladestrom)</option>
          <option value="off">Aus: nur Werte lesen</option>
        </select></div>
      <div class="hint">Im Trockenlauf siehst du in der Übersicht und im Protokoll, was der Regler tun würde. Die bisherige Steuerung (z. B. Loxone über easee_home) bleibt dabei unberührt. Phasenwechsel laufen im aktiven Betrieb über die Stromkreis-Grenzen (Phasenmodus der Box auf „automatisch“). 3 → 1 Phase klappt während des Ladens, zurück auf 3 Phasen erst nach dem Abstecken. Beim Abstecken gibt der Regler den Stromkreis wieder für 3 Phasen frei.</div>
    </div>

    <div class="card">
      <div class="card-title">Phasentest</div>
      <div class="hint" style="margin-bottom:12px">Diese Knöpfe schicken sofort einen Befehl an die Wallbox, auch im Trockenlauf. Nur mit angestecktem Auto verwenden. Die bisherige Steuerung aus Loxone kann die Werte jederzeit wieder überschreiben.</div>
      <div class="tiles">
        <div class="tile"><div class="k">Phasenmodus Box</div><div class="v" id="pt-mode">–</div><div class="s">muss „automatisch“ sein</div></div>
        <div class="tile"><div class="k">Lädt auf</div><div class="v" id="pt-phases">–</div><div class="s" id="pt-power"></div></div>
        <div class="tile"><div class="k">Ströme L1 / L2 / L3</div><div class="v" id="pt-currents">–</div><div class="s">gemessen</div></div>
        <div class="tile"><div class="k">Ladestrom-Grenze Box</div><div class="v" id="pt-charger">–</div><div class="s" id="pt-reason"></div></div>
        <div class="tile"><div class="k">Stromkreis L1 / L2 / L3</div><div class="v" id="pt-circuit">–</div><div class="s" id="pt-saved"></div></div>
      </div>
      <div class="btn-group">
        <button data-role="none" class="btn btn-secondary" onclick="phaseTest('current:6')">Laden mit 6 A</button>
        <button data-role="none" class="btn btn-secondary" onclick="phaseTest('current:10')">Laden mit 10 A</button>
        <button data-role="none" class="btn btn-secondary" onclick="phaseTest('current:0')">Pause (0 A)</button>
        <button data-role="none" class="btn btn-secondary" onclick="phaseTest('phases:1')">Auf 1 Phase</button>
        <button data-role="none" class="btn btn-secondary" onclick="phaseTest('phases:3')">Zurück auf 3 Phasen</button>
      </div>
      <div class="hint">Jeder Befehl und seine Antwort stehen im Protokoll. Die Werte oben aktualisieren sich von selbst, die Box meldet Änderungen meist nach 10 bis 60 Sekunden.</div>
    </div>
    <div class="card">
      <div class="card-title">Ströme und Leistung</div>
      <div class="row">
        <div class="field"><label>Mindeststrom (A)</label><input type="number" data-path="charging.min_current" data-role="none" min="6" max="32"></div>
        <div class="field"><label>Max. Strom 1-phasig (A, Auto)</label><input type="number" data-path="charging.max_current_1p" data-role="none" min="6" max="32"></div>
        <div class="field"><label>Max. Strom 3-phasig (A)</label><input type="number" data-path="charging.max_current_3p" data-role="none" min="6" max="32"></div>
      </div>
      <div class="row">
        <div class="field"><label>Netzspannung (V)</label><input type="number" data-path="charging.voltage" data-role="none"></div>
        <div class="field"><label>Reserve (W)</label><input type="number" data-path="charging.reserve_w" data-role="none" min="0" max="2000"></div>
        <div class="field"><label>Hysterese Batterievorrang (%)</label><input type="number" data-path="charging.battery_hysteresis" data-role="none" min="0" max="20"></div>
      </div>
    </div>
    <div class="card">
      <div class="card-title">Startwerte nach Neuinstallation</div>
      <div class="hint" style="margin-bottom:12px">Gelten nur, bis Loxone oder die Übersicht einen Wert setzt. Danach merkt sich das Plugin den zuletzt gesetzten Wert.</div>
      <div class="row">
        <div class="field"><label>Lademodus</label><select data-path="charging.default_mode" data-role="none" data-type="int" id="default_mode"></select></div>
        <div class="field"><label>Mindeststrom Min. Ladeleistung (A)</label><input type="number" data-path="charging.default_min_current" data-role="none"></div>
        <div class="field"><label>Strom Manuell (A)</label><input type="number" data-path="charging.default_manual_current" data-role="none"></div>
      </div>
      <div class="row">
        <div class="field"><label>Batterievorrang</label><select data-path="charging.battery_priority" data-type="bool" data-role="none"><option value="true">an</option><option value="false">aus</option></select></div>
        <div class="field"><label>SoC-Schwelle (%)</label><input type="number" data-path="charging.battery_soc_threshold" data-role="none" min="80" max="100"></div>
        <div class="field"><label>Phasen</label><select data-path="charging.phases" data-type="int" data-role="none"><option value="0">automatisch</option><option value="1">fest 1</option><option value="3">fest 3</option></select></div>
      </div>
      <div class="row">
        <div class="field"><label>Akku-Zuschuss ab SoC (%)</label><input type="number" data-path="charging.battery_boost_soc" data-role="none" min="50" max="100"></div>
        <div class="field"><label>Max. Akku-Zuschuss (W)</label><input type="number" data-path="charging.battery_boost_w" data-role="none" min="0" max="3000" step="50"></div>
        <div class="field"><label>Spielraum über Empfehlung (W)</label><input type="number" data-path="charging.tolerance_w" data-role="none" min="0" max="2000" step="50"></div>
      </div>
    </div>
    <div class="card">
      <div class="card-title">Zeiten</div>
      <div class="row">
        <div class="field"><label>Reglertakt (s)</label><input type="number" data-path="control.loop_s" data-role="none" min="5"></div>
        <div class="field"><label>Mittelung Überschuss (s)</label><input type="number" data-path="control.average_s" data-role="none"></div>
        <div class="field"><label>Stromwert höchstens alle (s)</label><input type="number" data-path="control.send_interval_s" data-role="none"></div>
      </div>
      <div class="row">
        <div class="field"><label>Start nach Überschuss für (s)</label><input type="number" data-path="control.start_delay_s" data-role="none"></div>
        <div class="field"><label>Pause nach Unterschreitung für (s)</label><input type="number" data-path="control.stop_delay_s" data-role="none"></div>
        <div class="field"><label>Neustart frühestens nach (s)</label><input type="number" data-path="control.restart_lock_s" data-role="none"></div>
      </div>
      <div class="row">
        <div class="field"><label>Startschub höchstens (s)</label><input type="number" data-path="control.start_boost_s" data-role="none" min="0" max="900"></div>
      </div>
    </div>
    <div class="card">
      <div class="card-title">Phasenumschaltung</div>
      <div class="field" style="max-width:520px"><label>Phasenautomatik (nur Modus PV-Überschuss)</label>
        <select data-path="control.phase_auto" data-role="none">
          <option value="off">Aus: Phasen nach Vorgabe set/phases (automatisch = fest 3)</option>
          <option value="dry">Trockenlauf: protokolliert, was die Automatik täte, Box bleibt bei der Vorgabe</option>
          <option value="live">Live: Automatik schaltet 1 ↔ 3 Phasen (set/phases wird ignoriert)</option>
        </select>
        <div class="hint">Test 16.12.: 20 Wechsel im laufenden Laden ohne Hänger (3→1 ca. 20 s, 1→3 ca. 40 s). Min. Ladeleistung und Max. Ladeleistung laden immer 3-phasig. Die Trockenlauf-Zeilen stehen im Protokoll mit „Trockenlauf Phasenautomatik“.</div></div>
      <div class="hint" style="margin-bottom:14px">1-phasig lädt das Auto mit 1,4–3,7 kW, 3-phasig mit 4,1–11 kW. Dazwischen liegt eine Lücke. Der Regler wechselt deshalb nur, wenn der Überschuss eine Weile klar über bzw. unter einer Schwelle liegt. Beispiel mit Startwerten: 10 min über 4.400 W → 3 Phasen, 5 min unter 4.000 W → 1 Phase.</div>
      <div class="row">
        <div class="field"><label>1 → 3 ab (W)</label><input type="number" data-path="control.to_3phase_w" data-role="none"></div>
        <div class="field"><label>… für (s)</label><input type="number" data-path="control.to_3phase_delay_s" data-role="none"></div>
      </div>
      <div class="row">
        <div class="field"><label>3 → 1 unter (W)</label><input type="number" data-path="control.to_1phase_w" data-role="none"></div>
        <div class="field"><label>… für (s)</label><input type="number" data-path="control.to_1phase_delay_s" data-role="none"></div>
      </div>
      <div class="row">
        <div class="field"><label>Sperre nach Umschaltung (s)</label><input type="number" data-path="control.phase_switch_lock_s" data-role="none"></div>
        <div class="field"><label>Höchstens pro Tag</label><input type="number" data-path="control.phase_switch_max_day" data-role="none"></div>
        <div class="field"><label>Pause beim Wechsel auf 3 (s)</label><input type="number" data-path="control.phase_switch_pause_s" data-role="none"></div>
      </div>
      <div class="field" style="max-width:520px"><label>Umschaltweg</label>
        <select data-path="control.phase_switch_method" data-role="none">
          <option value="circuit">Dynamische Stromkreis-Grenzen (flüchtig, bevorzugt)</option>
          <option value="phase_mode">phaseMode der Box (Flash, nur Rückfall)</option>
        </select>
        <div class="hint">Welcher Weg bei deiner Box funktioniert, klärt der Handtest (Schritt 3).</div></div>
    </div>
    <div class="btn-group"><button data-role="none" class="btn btn-primary" onclick="saveConfig()">Speichern</button></div>
  </section>

  <!-- ── Loxone-Import ─────────────────────────────────────────── -->
  <section id="page-loxone" class="page">
    <h2>Loxone-Import</h2>
    <div class="card">
      <div class="card-title">So kommen die Werte nach Loxone</div>
      <div class="hint">Im LoxBerry <strong>MQTT Gateway</strong> unter „Abonnements“ einmal <span class="mono" id="lox-sub">easeelox/state/#</span> und <span class="mono" id="lox-sub2">easeelox/bridge/#</span> abonnieren. Alle Werte sind Klartext, keine JSON-Zerlegung nötig.
        Befehle gehen per UDP an das Gateway (Standard-Port 11884) – ein Virtueller Ausgang <span class="mono">/dev/udp/&lt;loxberry&gt;/11884</span>, darunter je Zeile ein Virtueller Ausgang Befehl.</div>
      <div class="row" style="margin-top:14px">
        <div class="field" style="max-width:420px"><label>Protokoll im MQTT Gateway</label>
          <select id="loxone-protocol" data-role="none" onchange="renderLoxone()">
            <option value="udp">UDP (ein gemeinsamer Eingang)</option>
            <option value="http">HTTP (ein Virtueller Eingang pro Wert)</option>
          </select></div>
      </div>
    </div>
    <div class="card">
      <div class="card-title">Statuswerte → Virtuelle Eingänge</div>
      <div class="hint" id="loxone-state-hint" style="margin-bottom:10px"></div>
      <div style="overflow-x:auto; max-height:460px; overflow-y:auto">
        <table class="ga-table"><thead><tr id="loxone-state-thead"></tr></thead><tbody id="loxone-state-tbody"></tbody></table>
      </div>
    </div>
    <div class="card">
      <div class="card-title">Vorgaben → Virtuelle Ausgangsbefehle</div>
      <div class="hint" style="margin-bottom:10px"><span class="mono">&lt;v&gt;</span> ist Loxones Platzhalter für den Analogwert.</div>
      <div style="overflow-x:auto">
        <table class="ga-table"><thead><tr><th>Bezeichnung</th><th>Befehl bei EIN</th><th>Befehl bei AUS</th><th>Wert</th></tr></thead><tbody id="loxone-cmd-tbody"></tbody></table>
      </div>
    </div>
  </section>

  <!-- ── Protokoll ─────────────────────────────────────────────── -->
  <section id="page-log" class="page">
    <h2>Protokoll</h2>
    <div class="card">
      <div class="card-title">Entscheidungen und Ereignisse</div>
      <div class="hint" style="margin-bottom:10px">Moduswechsel, Vorgaben, Auto an/ab, Batterievorrang. Dazu jede Entscheidung des Reglers mit Grund (im Trockenlauf mit „Trockenlauf:“ davor) und jeder Befehl aus dem Phasentest.</div>
      <pre class="log" id="log-decisions"></pre>
    </div>
    <div class="card">
      <div class="card-title-row">
        <div class="card-title">Dienst-Log</div>
        <span><button data-role="none" class="btn btn-secondary btn-sm" onclick="restartService()">Dienst neu starten</button></span>
      </div>
      <div class="status-bar"><span class="status-dot" id="dot-svc2"></span><span id="txt-svc2">...</span></div>
      <pre class="log" id="log-svc"></pre>
    </div>
    <div class="card">
      <div class="card-title-row"><div class="card-title">Easee-Rohwerte</div><span class="card-toggle" id="toggle-raw" onclick="toggleLog('raw')">anzeigen &#9662;</span></div>
      <div class="log-hidden" id="log-raw"><table class="ga-table"><thead><tr><th>ID</th><th>Name</th><th>Wert</th><th>Zeit</th></tr></thead><tbody id="raw-tbody"></tbody></table></div>
    </div>
    <div class="card">
      <div class="card-title-row"><div class="card-title">Weboberfläche (api.cgi / Browser)</div><span class="card-toggle" id="toggle-api" onclick="toggleLog('api')">anzeigen &#9662;</span></div>
      <div class="log-hidden" id="log-api"><pre class="log" id="log-api-pre"></pre><pre class="log" id="log-client" style="margin-top:10px"></pre>
        <div class="hint">UI-Version <span id="ui-build"></span></div></div>
    </div>
  </section>

</main>
</div>
<div class="toast" id="toast"></div>

<div class="modal-backdrop" id="browse-backdrop" onclick="if(event.target===this) closeBrowse()">
  <div class="modal">
    <div class="card-title">MQTT-Topics auf dem Broker</div>
    <div class="hint" style="color:#9a9aa2" id="browse-hint">Lese 5 Sekunden mit ...</div>
    <input type="text" id="browse-filter" data-role="none" placeholder="Filter, z. B. smartmeter, power, soc" oninput="renderBrowse()" style="margin-top:8px">
    <div class="modal-list" id="browse-list"></div>
    <div class="btn-group" style="margin-bottom:0"><button data-role="none" class="btn btn-secondary btn-sm" onclick="browseTopics(browseTarget)">Neu lesen</button><button data-role="none" class="btn btn-secondary btn-sm" onclick="closeBrowse()">Schließen</button></div>
  </div>
</div>
</div>
<script>
const API = 'api.cgi';
const UI_BUILD = '0.3.22';
let CONFIG = null;        // zuletzt geladene Konfiguration
let ORIGINAL = {};        // path -> Wert beim Laden (fuer Aenderungsmarkierung)
let LIVE = null;
let FOUND_CHARGERS = [];
let browseTarget = null;
let BROWSE = [];

const MODES = [
  {n: 1, name: 'PV-Überschuss', desc: 'nur mit Überschuss'},
  {n: 2, name: 'Min. Ladeleistung', desc: 'Mindeststrom + Überschuss'},
  {n: 3, name: 'Max. Ladeleistung', desc: 'volle Leistung, 3-phasig'},
  {n: 4, name: 'Manuell', desc: 'fester Strom'},
];

const SOURCES = [
  {key: 'grid_power', lox: 'in/grid_w', title: 'Netzleistung', unit: 'W', need: 'grid',
   help: 'Nach Umrechnung muss gelten: Bezug positiv, Einspeisung negativ. Liefert dein Zähler es andersherum, „Vorzeichen umdrehen“ einschalten. kW-Werte mit Faktor 1000 umrechnen.'},
  {key: 'battery_soc', lox: 'in/battery_soc', title: 'Batterie-SoC (BYD)', unit: '%',
   help: 'Ladezustand der Hausbatterie in % (0–100). Viele Systeme senden ihn nur bei Änderung, deshalb gilt er bis zu 30 Minuten. Ohne diesen Wert gilt der Batterievorrang immer als aktiv.'},
  {key: 'battery_power', lox: 'in/battery_w', title: 'Batterieleistung (BYD)', unit: 'W',
   help: 'Nach Umrechnung muss gelten: Laden positiv, Entladen negativ. Wird oft nur bei Änderung gesendet, deshalb gilt der letzte Wert bis zu 30 Minuten.'},
  {key: 'car_soc', lox: '', title: 'Auto-SoC aus eigenem Topic', unit: '%', need: 'car_topic',
   help: 'Ladezustand des Autos in % (0–100). Gilt bis zu 30 Minuten nach dem letzten Wert.'},
];

// ── Hilfen ────────────────────────────────────────────────────────────
const CLIENT_LOG = [];
function clientLog(line) {
  CLIENT_LOG.push('[' + new Date().toLocaleTimeString('de-DE') + '] ' + line);
  if (CLIENT_LOG.length > 200) CLIENT_LOG.shift();
  const el = document.getElementById('log-client');
  if (el) el.textContent = CLIENT_LOG.join('\n');
}
function redact(d) {
  if (Array.isArray(d)) return d.map(redact);
  if (d && typeof d === 'object') { const o = {}; for (const k in d) o[k] = /pass|secret|token/i.test(k) ? '***' : redact(d[k]); return o; }
  return d;
}
// api() wirft nie, sondern liefert {error: ...}.
async function api(action, opts) {
  opts = opts || {};
  let url = API + '?action=' + encodeURIComponent(action);
  if (opts.query) url += '&' + opts.query;
  const init = { method: opts.method || 'GET', cache: 'no-store' };
  if (opts.body) { init.body = JSON.stringify(opts.body); init.headers = {'Content-Type': 'application/json'}; }
  const quiet = action === 'live' || action === 'service_status' || action === 'decisions';
  if (!quiet) clientLog('-> ' + init.method + ' ' + action);
  let res, text;
  try { res = await fetch(url, init); text = await res.text(); }
  catch (e) { clientLog('<- ' + action + ': Netzwerkfehler ' + e.message); return {error: 'Netzwerkfehler: ' + e.message}; }
  try {
    const data = JSON.parse(text);
    if (!quiet) clientLog('<- ' + action + ': ' + JSON.stringify(redact(data)).slice(0, 200));
    return data;
  } catch (e) {
    clientLog('<- ' + action + ': HTTP ' + res.status + ', kein JSON: ' + text.slice(0, 150));
    return {error: 'Unerwartete Antwort vom Server (HTTP ' + res.status + ')'};
  }
}
function toast(msg, ok) {
  const t = document.getElementById('toast');
  t.textContent = msg;
  t.className = 'toast show ' + (ok ? 'ok' : 'err');
  setTimeout(() => t.className = 'toast', 3000);
}
function esc(s) { return String(s == null ? '' : s).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;'); }
function byId(id) { return document.getElementById(id); }
function fmt(v, digits, unit) {
  if (v === undefined || v === null || v === '') return '–';
  const n = Number(v);
  if (isNaN(n)) return String(v);
  return n.toLocaleString('de-DE', {minimumFractionDigits: digits, maximumFractionDigits: digits}) + (unit ? ' ' + unit : '');
}
function prefix() { return (CONFIG && CONFIG.mqtt && CONFIG.mqtt.topic_prefix) || 'easeelox/'; }

// ── Navigation ────────────────────────────────────────────────────────
function showPage(name) {
  const item = document.querySelector('.nav-item[data-page="' + name + '"]');
  if (!item) return;
  document.querySelectorAll('.nav-item').forEach(i => i.classList.remove('active'));
  document.querySelectorAll('.page').forEach(p => p.classList.remove('active'));
  item.classList.add('active');
  byId('page-' + item.dataset.page).classList.add('active');
  if (item.dataset.page === 'loxone') renderLoxone();
  if (item.dataset.page === 'log') pollLogs();
  if (location.hash !== '#' + name) history.replaceState(null, '', '#' + name);
}
document.querySelectorAll('.nav-item').forEach(item => item.addEventListener('click', () => showPage(item.dataset.page)));
function toggleLog(name) {
  const el = byId('log-' + name), btn = byId('toggle-' + name);
  const show = el.classList.toggle('log-hidden') === false;
  btn.textContent = show ? 'verbergen ▴' : 'anzeigen ▾';
}

// ── Formular <-> Konfiguration ────────────────────────────────────────
function getPath(obj, path) { return path.split('.').reduce((o, k) => (o == null ? undefined : o[k]), obj); }
function setPath(obj, path, val) {
  const ks = path.split('.'); let o = obj;
  for (let i = 0; i < ks.length - 1; i++) { o[ks[i]] = o[ks[i]] || {}; o = o[ks[i]]; }
  o[ks[ks.length - 1]] = val;
}
function isToggle(el) { return el.classList.contains('toggle'); }
function readField(el) {
  if (isToggle(el)) return el.dataset.checked === 'true';
  if (el.type === 'number') return el.value === '' ? null : Number(el.value);
  if (el.dataset.type === 'int') return parseInt(el.value, 10);
  if (el.dataset.type === 'bool') return el.value === 'true';
  return el.value;
}
function writeField(el, v) {
  if (isToggle(el)) { el.dataset.checked = v ? 'true' : 'false'; return; }
  if (el.type === 'password') { el.value = ''; return; }
  el.value = (v === undefined || v === null) ? '' : String(v);
}
function fields() { return Array.from(document.querySelectorAll('[data-path]')); }

function fillConfig(c) {
  CONFIG = c;
  ORIGINAL = {};
  fields().forEach(el => {
    const p = el.dataset.path;
    writeField(el, getPath(c, p));
    ORIGINAL[p] = readField(el);
  });
  byId('easee_password').placeholder = c.easee && c.easee.password_set ? 'gespeichert – leer lassen = unverändert' : '';
  byId('mqtt_password').placeholder = c.mqtt && c.mqtt.password_set ? 'gespeichert – leer lassen = unverändert' : '';
  byId('local-broker-info').textContent = c.local_broker_info ? 'LoxBerry-Broker: ' + c.local_broker_info : 'Kein Broker im MQTT Gateway eingetragen';
  applyBrokerVisibility();
  applySourceVisibility();
  const p = prefix();
  byId('mode-topic').textContent = p + 'set/mode';
  byId('car-soc-topic').textContent = p + 'in/car_soc';
  document.querySelectorAll('.lox-in').forEach(el => { el.textContent = p + el.dataset.lox; });
  byId('lox-sub').textContent = p + 'state/#';
  byId('lox-sub2').textContent = p + 'bridge/#';
  updateDirty();
}

function collectConfig() {
  const out = {};
  fields().forEach(el => {
    const v = readField(el);
    if (el.type === 'number' && v === null) return; // leer = Startwert behalten
    setPath(out, el.dataset.path, v);
  });
  return out;
}

// Aenderungen markieren: Feld, Seite und Menuepunkt.
function updateDirty() {
  const dirtyPages = new Set();
  fields().forEach(el => {
    const v = readField(el);
    const changed = el.type === 'password' ? v !== '' : v !== ORIGINAL[el.dataset.path];
    const f = el.closest('.field') || el.closest('.checkfield');
    if (f) f.classList.toggle('changed', changed);
    if (changed) { const pg = el.closest('.page'); if (pg) dirtyPages.add(pg.id.replace('page-', '')); }
  });
  document.querySelectorAll('.page').forEach(pg => pg.classList.toggle('dirty', dirtyPages.has(pg.id.replace('page-', ''))));
  document.querySelectorAll('.nav-item').forEach(n => n.classList.toggle('dirty', dirtyPages.has(n.dataset.page)));
  return dirtyPages.size > 0;
}
document.addEventListener('input', e => { if (e.target.dataset && e.target.dataset.path) updateDirty(); });
document.addEventListener('change', e => { if (e.target.dataset && e.target.dataset.path) updateDirty(); });
window.addEventListener('beforeunload', e => { if (updateDirty()) { e.preventDefault(); e.returnValue = ''; } });

function toggleCfg(id) {
  const el = byId(id);
  el.dataset.checked = el.dataset.checked === 'true' ? 'false' : 'true';
  applyBrokerVisibility();
  updateDirty();
}
function applyBrokerVisibility() {
  const local = byId('use_local_broker').dataset.checked === 'true';
  byId('local-broker-bar').style.display = local ? '' : 'none';
  byId('external-broker-fields').style.display = local ? 'none' : '';
}

async function loadConfig() {
  const c = await api('config');
  if (c.error) { toast(c.error, false); return; }
  fillConfig(c);
}
async function saveConfig() {
  const r = await api('config', {method: 'POST', body: collectConfig()});
  if (!r.ok) { toast(r.error || 'Fehler beim Speichern', false); return; }
  toast('Gespeichert – Dienst startet neu', true);
  await loadConfig();
}

// ── Konto ─────────────────────────────────────────────────────────────
async function testEasee() {
  const st = byId('easee-test-status');
  st.textContent = 'Teste ...';
  const r = await api('easee_test', {method: 'POST', body: {username: byId('easee_username').value, password: byId('easee_password').value}});
  if (!r.ok) { st.textContent = 'Fehlgeschlagen: ' + (r.error || 'unbekannt'); toast('Login fehlgeschlagen', false); return; }
  FOUND_CHARGERS = r.chargers || [];
  let msg = 'Login erfolgreich, Zugangsdaten gespeichert.';
  if (r.picked) msg += ' Wallbox ' + r.picked.name + ' übernommen.';
  else if (FOUND_CHARGERS.length) msg += ' ' + FOUND_CHARGERS.length + ' Wallbox(en) im Konto gefunden.';
  if (r.chargers_error) msg += ' ' + r.chargers_error;
  st.textContent = msg;
  toast('Login erfolgreich und gespeichert', true);
  // Nur die Konto-Felder neu laden, andere ungespeicherte Aenderungen bleiben.
  const keep = collectConfig();
  await loadConfig();
  fields().forEach(el => {
    const p = el.dataset.path;
    if (p.startsWith('easee.') || el.type === 'password') return;
    const v = getPath(keep, p);
    if (v !== undefined) writeField(el, v);
  });
  applyBrokerVisibility(); applySourceVisibility(); updateDirty();
  renderChargerPick();
}
function renderChargerPick() {
  const f = byId('charger-pick-field');
  if (FOUND_CHARGERS.length < 1) { f.style.display = 'none'; return; }
  f.style.display = '';
  byId('charger-pick').innerHTML = '<option value="">– auswählen –</option>' +
    FOUND_CHARGERS.map((c, i) => '<option value="' + i + '">' + esc(c.name) + ' (' + esc(c.id) + ')</option>').join('');
}
function pickCharger() {
  const c = FOUND_CHARGERS[byId('charger-pick').value];
  if (!c) return;
  byId('charger_id').value = c.id;
  byId('charger_name').value = c.name;
  updateDirty();
}

// ── Quellen ───────────────────────────────────────────────────────────
function renderSourceCards() {
  byId('source-cards').innerHTML = SOURCES.map(s => `
    <div class="card" id="srccard-${s.key}">
      <div class="card-title">${s.title}</div>
      <div class="row">
        <div class="field" style="flex:3"><label>MQTT-Topic</label>
          <div class="inline"><input type="text" id="src-${s.key}-topic" data-path="sources.${s.key}.topic" data-role="none" placeholder="${s.lox ? 'leer = Wert kommt von Loxone' : 'leer = nicht verwendet'}">
          <button data-role="none" class="btn btn-secondary btn-sm" onclick="browseTopics('${s.key}')">Suchen</button></div></div>
        <div class="field"><label>JSON-Feld (optional)</label><input type="text" id="src-${s.key}-key" data-path="sources.${s.key}.json_key" data-role="none" placeholder="z. B. value"><div class="hint">Nur wenn das Topic JSON enthält. „Suchen“ trägt es selbst ein.</div></div>
        <div class="field"><label>Faktor</label><input type="number" step="any" data-path="sources.${s.key}.factor" data-role="none"><div class="hint">1 = Wert passt schon. 1000 = Quelle liefert kW.</div></div>
      </div>
      <div class="checkfield" style="${s.unit === '%' ? 'display:none' : ''}"><div class="toggle" id="src-${s.key}-invert" data-path="sources.${s.key}.invert" onclick="toggleCfg('src-${s.key}-invert')"></div>
        <label onclick="toggleCfg('src-${s.key}-invert')">Vorzeichen umdrehen</label></div>
      <div class="hint">${s.help}</div>
      ${s.lox ? `<div class="hint">Topic leer lassen, wenn Loxone den Wert schickt: dann gilt <span class="mono lox-in" data-lox="${s.lox}">easeelox/${s.lox}</span> (Wert direkt, ohne JSON).</div>` : ''}
      <div class="src-val" id="val-${s.key}"></div>
    </div>`).join('');
}
function applySourceVisibility() {
  const surplus = byId('surplus_mode').value, car = byId('car_soc_mode').value;
  byId('srccard-grid_power').style.display = surplus !== 'loxone' ? '' : 'none';
  byId('srccard-car_soc').style.display = car === 'topic' ? '' : 'none';
  byId('car-soc-loxone').style.display = car === 'loxone' ? '' : 'none';
}
function sourceText(s, unit) {
  if (!s || !s.topic) return {cls: '', txt: ''};
  if (s.topic.indexOf('/') < 0 && s.topic.indexOf('_') >= 0 && (s.age_s === undefined || s.age_s === null))
    return {cls: 'err', txt: 'Das sieht nach dem Loxone-Namen aus dem MQTT Gateway aus (_ statt /). Hier wird das echte MQTT-Topic gebraucht: „Suchen“ klicken, der Name dient dann als Filter.'};
  if (s.age_s === undefined || s.age_s === null) return {cls: 'err', txt: 'Noch kein Wert empfangen (gespeichertes Topic: ' + s.topic + ')'};
  const age = s.age_s < 120 ? s.age_s + ' s' : Math.round(s.age_s / 60) + ' min';
  if (s.error) return {cls: 'err', txt: 'Fehler: ' + s.error + ' – Rohwert „' + s.raw + '“'};
  const val = fmt(s.value, unit === '%' ? 0 : 0, unit);
  return {cls: s.fresh ? 'ok' : 'old', txt: 'Letzter Wert: ' + val + ' (vor ' + age + ', Rohwert „' + s.raw + '“)' + (s.fresh ? '' : ' – veraltet')};
}
function updateSourceValues(l) {
  const src = (l && l.sources) || {};
  SOURCES.forEach(s => { const t = sourceText(src[s.key], s.unit); const el = byId('val-' + s.key); el.className = 'src-val ' + t.cls; el.textContent = t.txt; });
  const t = sourceText(src.car_soc, '%'); const el = byId('val-car_soc_loxone');
  el.className = 'src-val ' + t.cls; el.textContent = byId('car_soc_mode').value === 'loxone' ? t.txt : '';
}

async function browseTopics(key) {
  browseTarget = key;
  // Was im Topic-Feld steht, wird Filter - auch in der Schreibweise des
  // MQTT Gateways mit _ statt / (z. B. smartmeter-ng_EVU_Total_Power_raw_value).
  const cur = byId('src-' + key + '-topic');
  if (cur && cur.value) byId('browse-filter').value = cur.value;
  byId('browse-backdrop').classList.add('show');
  byId('browse-hint').textContent = 'Lese 5 Sekunden alle Topics mit ...';
  byId('browse-list').innerHTML = '';
  const r = await api('mqtt_browse', {query: 'seconds=5'});
  if (r.error) { byId('browse-hint').textContent = r.error; return; }
  BROWSE = r.topics || [];
  byId('browse-hint').textContent = BROWSE.length + ' Topics gefunden. Klick übernimmt Topic und JSON-Feld.';
  renderBrowse();
}
// Jede Zahl wird ein eigener Eintrag: bei JSON-Payloads je Zahlenfeld eine
// Zeile "Topic › Feld", ein Klick setzt Topic UND JSON-Feld.
function flattenNumbers(obj, prefix, out) {
  if (obj === null || obj === undefined) return out;
  if (typeof obj === 'number' || (typeof obj === 'string' && obj.trim() !== '' && !isNaN(Number(obj)))) { out.push([prefix, obj]); return out; }
  if (typeof obj === 'object' && !Array.isArray(obj)) for (const k of Object.keys(obj)) flattenNumbers(obj[k], prefix ? prefix + '.' + k : k, out);
  return out;
}
function browseEntries() {
  const rows = [];
  BROWSE.forEach(t => {
    let obj = null;
    try { const o = JSON.parse(t.payload); if (o && typeof o === 'object') obj = o; } catch (e) {}
    if (!obj) { rows.push({topic: t.topic, key: '', value: t.payload}); return; }
    const nums = flattenNumbers(obj, '', []);
    if (!nums.length) rows.push({topic: t.topic, key: '', value: t.payload, noNumber: true});
    // "timestamp"-Felder sind fast nie gemeint - ans Ende
    nums.sort((x, y) => (/time/i.test(x[0]) ? 1 : 0) - (/time/i.test(y[0]) ? 1 : 0));
    nums.forEach(n => rows.push({topic: t.topic, key: n[0], value: String(n[1])}));
  });
  return rows;
}
function renderBrowse() {
  const norm = x => String(x).toLowerCase().replace(/[\/ %.]/g, '_');
  const q = norm(byId('browse-filter').value);
  const list = browseEntries().filter(r => !q || norm(r.topic + '_' + r.key).includes(q) || norm(r.value).includes(q)).slice(0, 400);
  byId('browse-list').innerHTML = list.map((r, i) => '<div class="modal-item" data-i="' + i + '"><span class="name">' + esc(r.topic) +
    (r.key ? ' <span style="color:#7cc22a">› ' + esc(r.key) + '</span>' : '') +
    '</span><span class="meta" title="' + esc(r.value) + '">' + esc(r.value) + '</span></div>').join('');
  byId('browse-list').querySelectorAll('.modal-item').forEach(it => it.onclick = () => chooseEntry(list[it.dataset.i]));
}
function chooseEntry(r) {
  const input = byId('src-' + browseTarget + '-topic');
  if (input) input.value = r.topic;
  const keyEl = byId('src-' + browseTarget + '-key');
  if (keyEl) keyEl.value = r.key;
  closeBrowse();
  updateDirty();
  toast('Übernommen: ' + r.topic + (r.key ? ' › ' + r.key : '') + ' – bitte speichern', true);
}
function closeBrowse() { byId('browse-backdrop').classList.remove('show'); }

// ── Übersicht / Live ──────────────────────────────────────────────────
function renderModeButtons() {
  byId('mode-buttons').innerHTML = MODES.map(m => '<button data-role="none" class="mode-btn" data-mode="' + m.n + '" onclick="setMode(' + m.n + ')"><span class="n">' + m.n + ' · ' + m.desc + '</span>' + m.name + '</button>').join('');
  document.querySelectorAll('.amp-select').forEach(sel => {
    let h = ''; for (let a = 6; a <= 32; a++) h += '<option value="' + a + '">' + a + ' A</option>';
    sel.innerHTML = h;
  });
  byId('default_mode').innerHTML = MODES.map(m => '<option value="' + m.n + '">' + m.n + ' ' + m.name + '</option>').join('');
}
async function setMode(n) {
  const r = await api('set', {method: 'POST', body: {name: 'mode', value: String(n)}});
  toast(r.ok ? 'Modus ' + MODES[n - 1].name + ' gesendet' : (r.error || 'Fehler'), !!r.ok);
  setTimeout(pollLive, 800);
}
async function sendSet(name, value) {
  if (value === undefined) value = byId('set-' + name).value;
  const r = await api('set', {method: 'POST', body: {name, value: String(value)}});
  toast(r.ok ? 'Gesendet' : (r.error || 'Fehler'), !!r.ok);
  setTimeout(pollLive, 800);
}
function toggleBatteryPriority() {
  const on = byId('set-battery_priority').dataset.checked !== 'true';
  byId('set-battery_priority').dataset.checked = on ? 'true' : 'false';
  sendSet('battery_priority', on ? 1 : 0);
}
function setDot(id, ok) { byId(id).className = 'status-dot ' + (ok === null ? '' : ok ? 'ok' : 'err'); }

function applyLive(r) {
  const svc = r.service || {};
  setDot('dot-svc', !!svc.running); setDot('dot-svc2', !!svc.running);
  const svcTxt = 'Dienst easeelox: ' + (svc.running ? 'läuft' : (svc.status || 'aus')) + (svc.pid ? ' (PID ' + svc.pid + ')' : '');
  byId('txt-svc').textContent = svcTxt; byId('txt-svc2').textContent = svcTxt;
  const l = r.live;
  LIVE = l;
  if (!l) { byId('txt-easee').textContent = 'Easee: keine Daten vom Dienst'; setDot('dot-easee', false); return; }
  const stale = r.age_s !== null && r.age_s > 60;
  const notice = byId('setup-notice');
  if (l.missing && l.missing.length) { notice.style.display = ''; notice.textContent = 'Noch einzurichten: ' + l.missing.join(', ') + ' (Seite Konto).'; }
  else if (stale) { notice.style.display = ''; notice.textContent = 'Der Dienst hat seit ' + r.age_s + ' s keine Werte geschrieben – läuft er?'; }
  else notice.style.display = 'none';

  const sigOk = l.signalr === 'connected';
  setDot('dot-easee', sigOk);
  byId('txt-easee').textContent = 'Easee-Cloud: ' + (sigOk ? 'verbunden (SignalR)' : (l.easee || 'getrennt'));
  setDot('dot-mqtt', l.mqtt === 'verbunden');
  byId('txt-mqtt').textContent = 'MQTT: ' + l.mqtt;

  const st = l.state || {};
  document.querySelectorAll('.mode-btn').forEach(b => b.classList.toggle('active', String(b.dataset.mode) === st.mode));
  byId('t-status').textContent = st.status || '–';
  byId('t-opmode').textContent = l.op_mode_text ? 'Box: ' + l.op_mode_text : '';
  byId('t-power').textContent = fmt(st.power_w, 0, 'W');
  byId('t-current').textContent = st.current_a !== undefined ? 'Ladestrom-Vorgabe ' + st.current_a + ' A' : '';
  byId('t-phases').textContent = st.phases || '–';
  byId('t-phases-s').textContent = 'Vorgabe ' + ({'0': 'automatisch', '1': 'fest 1', '3': 'fest 3'}[st.phases_setting] || '–');
  const sp = l.surplus || {};
  byId('t-surplus').textContent = sp.valid ? fmt(sp.avg_w, 0, 'W') : '–';
  byId('t-surplus-s').textContent = sp.valid ? 'jetzt ' + fmt(sp.now_w, 0, 'W') + ', Batterieanteil ' + fmt(sp.battery_share_w, 0, 'W') : (sp.reason || '');
  byId('t-grid').textContent = fmt(st.grid_w, 0, 'W');
  byId('t-bat').textContent = fmt(st.battery_soc, 0, '%');
  byId('t-bat-s').textContent = (st.battery_w !== undefined ? fmt(st.battery_w, 0, 'W') + ' · ' : '') + (sp.battery_first ? 'Vorrang aktiv' : 'Vorrang aus');
  byId('t-car').textContent = fmt(st.car_soc, 0, '%');
  byId('t-car-s').textContent = st.car_connected === '1' ? 'Auto angesteckt' : (st.car_connected === '0' ? 'kein Auto' : '');
  byId('t-session').textContent = fmt(st.session_kwh, 2, 'kWh');
  byId('t-pv').textContent = st.session_pv_share !== undefined ? 'PV-Anteil ca. ' + st.session_pv_share + ' %' : '';
  byId('t-total').textContent = fmt(st.total_kwh, 1, 'kWh');
  byId('t-lastobs').textContent = l.last_observation ? 'letzter Wert ' + new Date(l.last_observation).toLocaleTimeString('de-DE') : '';

  const s = l.settings || {};
  ['min_current', 'manual_current', 'phases', 'battery_boost_soc', 'battery_boost_w', 'tolerance_w'].forEach(k => { const el = byId('set-' + k); if (document.activeElement !== el && s[k] !== undefined) el.value = s[k]; });
  byId('set-battery_priority').dataset.checked = s.battery_priority ? 'true' : 'false';
  const th = byId('set-battery_soc_threshold');
  if (document.activeElement !== th && s.battery_soc_threshold) { th.value = s.battery_soc_threshold; byId('set-threshold-label').textContent = s.battery_soc_threshold + ' %'; }

  applyControl(l, st);
  applyBox(l);
  updateSourceValues(l);
  renderRaw(l.raw || []);
}
const PHASE_MODE_TEXT = {1: 'fest 1-phasig', 2: 'automatisch', 3: 'fest 3-phasig'};
function applyBox(l) {
  const b = l.box || {};
  const a = v => (v === undefined || v === null) ? '–' : (Math.round(v * 10) / 10).toLocaleString('de-DE');
  byId('pt-mode').textContent = PHASE_MODE_TEXT[b.phase_mode] || (b.phase_mode ? String(b.phase_mode) : '–');
  byId('pt-phases').textContent = b.phases ? b.phases + (b.phases === 1 ? ' Phase' : ' Phasen') : '–';
  byId('pt-power').textContent = b.power_w !== undefined ? fmt(b.power_w, 0, 'W') : '';
  byId('pt-currents').textContent = b.currents ? b.currents.map(a).join(' / ') + ' A' : '–';
  byId('pt-charger').textContent = b.charger_dynamic !== undefined ? a(b.charger_dynamic) + ' A' : '–';
  byId('pt-reason').textContent = b.reason_no_current ? 'Strombegrenzung: ' + reasonText(b.reason_no_current) + ' (Code ' + b.reason_no_current + ')' : '';
  byId('pt-circuit').textContent = b.circuit_dynamic ? b.circuit_dynamic.map(a).join(' / ') + ' A' : '–';
  byId('pt-saved').textContent = b.circuit_saved ? 'vor dem Test: ' + b.circuit_saved.join(' / ') + ' A' : 'dynamische Grenzen';
}
async function phaseTest(cmd) {
  const r = await api('phasetest', {method: 'POST', body: {cmd}});
  toast(r.ok ? 'Befehl gesendet: ' + cmd : (r.error || 'Fehler'), !!r.ok);
  setTimeout(pollLive, 1500);
}
function applyControl(l, st) {
  const c = l.control || {}, t = c.target || {}, sent = c.sent || {};
  const dry = c.mode === 'dry', live = c.mode === 'live';
  const n = byId('control-notice');
  n.className = 'notice' + (live ? ' ok' : '');
  n.textContent = live ? 'Regler aktiv: Easee-Lox steuert den Ladestrom der Wallbox.'
    : dry ? 'Trockenlauf: Der Regler rechnet und protokolliert, was er tun würde, sendet aber nichts an die Wallbox.'
    : 'Regler aus: Easee-Lox liest nur Werte und rechnet den Überschuss.';
  byId('reg-mode').textContent = live ? '· aktiv' : dry ? '· Trockenlauf' : '· aus';
  byId('reg-k-target').textContent = dry ? 'Würde jetzt' : 'Entscheidung';
  byId('reg-k-sent').textContent = dry ? 'Würde gesendet haben' : 'Zuletzt gesendet';
  if (c.mode === 'off') { byId('reg-target').textContent = '–'; byId('reg-reason').textContent = 'Regler aus'; }
  else if (st.car_connected !== '1') { byId('reg-target').textContent = 'nichts'; byId('reg-reason').textContent = t.reason || 'kein Auto angesteckt'; }
  else {
    byId('reg-target').textContent = t.charge ? t.current_a + ' A · ' + t.phases + '-phasig' : 'Pause';
    byId('reg-reason').textContent = t.reason || '';
  }
  byId('reg-sent').textContent = sent.known ? (sent.amps === 0 ? '0 A (Pause)' : sent.amps + ' A · ' + sent.phases + '-phasig') : '–';
  byId('reg-sent-s').textContent = sent.error ? 'Fehler: ' + sent.error
    : (sent.known && sent.at ? 'um ' + new Date(sent.at).toLocaleTimeString('de-DE') : '') + (sent.pending ? ' · höherer Wert wartet auf Sendeabstand' : '');
  byId('reg-switches').textContent = st.phase_switches_today || '0';
  byId('reg-switches-s').textContent = dry ? 'simuliert' : (live ? 'über Stromkreis' : '');
}
// Easee "reasonForNoCurrent" (Observation 96), Texte nach pyeasee.
const REASON_NO_CURRENT = {
  0: 'kein Grund, lädt oder ist bereit', 1: 'Höchstgrenze des Stromkreises zu niedrig', 2: 'dynamische Grenze des Stromkreises zu niedrig',
  3: 'Offline-Grenze zu niedrig', 4: 'Absicherung des Stromkreises zu niedrig', 5: 'wartet in der Warteschlange', 6: 'wartet (voll)',
  7: 'unzulässiger Netztyp', 8: 'keine Stromanforderung erhalten', 9: 'nicht mit Master verbunden', 10: 'Equalizer-Strom zu niedrig',
  11: 'Phase nicht angeschlossen', 25: 'begrenzt durch Absicherung des Stromkreises', 26: 'begrenzt durch Höchstgrenze des Stromkreises',
  27: 'begrenzt durch dynamische Grenze des Stromkreises', 28: 'begrenzt durch Equalizer', 29: 'begrenzt durch Lastverteilung',
  30: 'begrenzt durch Offline-Einstellungen', 50: 'kein Auto angesteckt oder Auto fordert keinen Strom', 51: 'Max. Ladestrom der Box zu niedrig',
  52: 'dynamischer Ladestrom der Box zu niedrig (Pause)', 53: 'Box deaktiviert', 54: 'wartet auf Zeitplan oder Freischaltung',
  55: 'wartet auf Freischaltung', 56: 'Box im Fehlerzustand', 57: 'Auto verhält sich unregelmäßig', 75: 'begrenzt durch das Ladekabel',
  76: 'begrenzt durch Zeitplan', 77: 'begrenzt durch Max. Ladestrom der Box', 78: 'begrenzt durch die Vorgabe des Reglers (dynamischer Ladestrom)',
  79: 'Auto lädt nicht', 80: 'begrenzt durch lokale Einstellung', 81: 'begrenzt durch das Auto', 100: 'nicht definiert'
};
function reasonText(c) { return REASON_NO_CURRENT[c] || 'Code laut Easee'; }
function renderRaw(raw) {
  byId('raw-tbody').innerHTML = raw.map(o => '<tr><td class="mono">' + o.id + '</td><td>' + esc(o.name) + '</td><td class="mono">' + esc(o.value) +
    '</td><td class="mono">' + new Date(o.time).toLocaleTimeString('de-DE') + '</td></tr>').join('');
}
async function pollLive() {
  const r = await api('live');
  if (!r.error) applyLive(r);
}

// ── Protokoll ─────────────────────────────────────────────────────────
async function pollLogs() {
  const d = await api('decisions');
  if (d.log !== undefined) byId('log-decisions').textContent = d.log || '(noch keine Einträge)';
  const s = await api('service_status');
  if (s.log !== undefined) { const el = byId('log-svc'); el.textContent = s.log; el.scrollTop = el.scrollHeight; }
  if (!byId('log-api').classList.contains('log-hidden')) {
    const a = await api('api_log');
    if (a.log !== undefined) byId('log-api-pre').textContent = a.log;
  }
}
async function restartService() {
  const r = await api('service_restart', {method: 'POST'});
  toast(r.ok ? 'Dienst wird neu gestartet' : 'Fehler beim Neustart', !!r.ok);
}

// ── Loxone-Import ─────────────────────────────────────────────────────
const STATE_TOPICS = [
  ['mode', 'aktiver Modus 1–4'], ['mode_name', 'Modus als Text'], ['status', 'Status als Text'],
  ['status_code', '0 kein Auto, 1 wartet, 2 lädt PV, 3 lädt Netz, 4 pausiert, 5 Phasenwechsel, 6 fertig, 9 Fehler'],
  ['power_w', 'Ladeleistung W'], ['current_a', 'Ladestrom-Vorgabe A'], ['phases', 'aktive Phasen'],
  ['surplus_w', 'Überschuss W (gemittelt)'], ['surplus_now_w', 'Überschuss W (aktuell)'],
  ['session_kwh', 'Energie dieser Ladung'], ['session_pv_share', 'PV-Anteil dieser Ladung %'],
  ['total_kwh', 'Zählerstand Box'], ['car_connected', 'Auto angesteckt 0/1'], ['car_soc', 'Auto-SoC %'],
  ['grid_w', 'Netzleistung W'], ['battery_soc', 'Batterie-SoC %'], ['battery_w', 'Batterieleistung W'],
  ['battery_priority_active', 'Batterievorrang gerade aktiv 0/1'], ['phase_switches_today', 'Phasenwechsel heute'],
  ['control', 'Regler: aus / trockenlauf / aktiv'], ['control_reason', 'Begründung der letzten Entscheidung (Text)'],
  ['target_charge', 'Regler will laden 0/1'], ['target_current_a', 'Regler-Ziel Ladestrom A'], ['target_phases', 'Regler-Ziel Phasen'],
];
const BRIDGE_TOPICS = [['status', 'online/offline'], ['signalr', 'connected/disconnected'], ['heartbeat', 'Unix-Zeit alle 60 s (Watchdog)']];
const SET_TOPICS = [
  ['set/mode', 'Lademodus', 'analog', '1–4'], ['set/min_current', 'Mindeststrom', 'analog', '6–32 A'],
  ['set/manual_current', 'Strom Manuell', 'analog', '6–32 A'], ['set/battery_priority', 'Batterievorrang', 'bool', '0/1'],
  ['set/battery_soc_threshold', 'SoC-Schwelle', 'analog', '80–100 %'], ['set/battery_boost_soc', 'Akku-Zuschuss ab SoC', 'analog', '50–100 %'], ['set/battery_boost_w', 'Max. Akku-Zuschuss / erhöhter Spielraum', 'analog', '0–3000 W'], ['set/tolerance_w', 'Spielraum über Empfehlung', 'analog', '0–2000 W'], ['in/recommend_kw', 'Empfehlung Energiemanager (Quelle „Empfehlung“)', 'analog', 'kW'], ['set/phases', 'Phasen', 'analog', '0 auto, 1, 3'], ['set/allow', 'Laden erlaubt (Wallbox-Baustein, Ausgang „Laden erlaubt“), 0 = Pause in jedem Modus', 'bool', '0/1'],
  ['in/grid_w', 'Netzleistung (wenn kein Topic eingetragen)', 'analog', 'W, Bezug +'], ['in/battery_soc', 'Batterie-SoC (wenn kein Topic)', 'analog', '0–100 %'], ['in/battery_w', 'Batterieleistung (wenn kein Topic)', 'analog', 'W, Laden +'], ['in/car_soc', 'Auto-SoC', 'analog', '0–100 %'], ['in/surplus_w', 'Überschuss (nur wenn Loxone rechnet)', 'analog', 'W'],
];
function roCell(v, title) {
  return '<td><input type="text" class="mono" readonly data-role="none" value="' + esc(v) + '"' + (title ? ' title="' + esc(title) + '"' : '') + ' onclick="this.select()"></td>';
}
function renderLoxone() {
  const p = byId('topic_prefix').value || prefix();
  const proto = byId('loxone-protocol').value;
  const all = STATE_TOPICS.map(t => [p + 'state/' + t[0], t[1], t[0]]).concat(BRIDGE_TOPICS.map(t => [p + 'bridge/' + t[0], t[1], 'bridge_' + t[0]]));
  if (proto === 'udp') {
    byId('loxone-state-hint').textContent = 'Je Zeile einen Virtuellen UDP-Eingang-Befehl anlegen: Bezeichnung frei, Befehlserkennung aus Spalte 2.';
    byId('loxone-state-thead').innerHTML = '<th>Bezeichnung</th><th>Befehlserkennung</th><th>Bedeutung</th>';
    byId('loxone-state-tbody').innerHTML = all.map(t => '<tr>' + roCell('Easee ' + t[2]) + roCell('MQTT:\\i' + t[0] + '=\\i\\v') + '<td>' + esc(t[1]) + '</td></tr>').join('');
  } else {
    byId('loxone-state-hint').textContent = 'Je Zeile einen Virtuellen Eingang anlegen, Bezeichnung exakt wie in Spalte 1.';
    byId('loxone-state-thead').innerHTML = '<th>Bezeichnung (= Name des Virtuellen Eingangs)</th><th>Bedeutung</th>';
    byId('loxone-state-tbody').innerHTML = all.map(t => '<tr>' + roCell(t[0].replace(/[\/ %]/g, '_')) + '<td>' + esc(t[1]) + '</td></tr>').join('');
  }
  byId('loxone-cmd-tbody').innerHTML = SET_TOPICS.map(t => {
    const topic = p + t[0];
    if (t[2] === 'bool') return '<tr>' + roCell('Easee ' + t[1]) + roCell('retain ' + topic + ' 1') + roCell('retain ' + topic + ' 0') + '<td>' + esc(t[3]) + '</td></tr>';
    return '<tr>' + roCell('Easee ' + t[1]) + roCell('retain ' + topic + ' <v>') + roCell('') + '<td>' + esc(t[3]) + '</td></tr>';
  }).join('');
}


// Erklaerung je Feld: wird beim Start unter das Feld geschrieben.
// label ersetzt die Feldbeschriftung, wo die kurze Form unklar ist.
const HELP = {
  'charging.min_current': {t: 'Kleinster Strom, mit dem geladen wird. Easee und fast alle Autos: 6 A. Das sind 1-phasig ca. 1,4 kW, 3-phasig ca. 4,1 kW.'},
  'charging.max_current_1p': {t: 'Höchster Strom, den dein Auto auf einer Phase zieht (Skoda meist 16 A = 3,7 kW). Mehr Überschuss braucht 3 Phasen.'},
  'charging.max_current_3p': {t: 'Obergrenze bei 3 Phasen. 16 A = 11 kW. Nicht höher als die Absicherung der Wallbox.'},
  'charging.voltage': {t: 'Nur zum Umrechnen von Watt in Ampere. 230 V passt fast immer.'},
  'charging.reserve_w': {t: 'Dieser Teil des Überschusses wird nie ans Auto gegeben, damit bei einer Wolke nicht sofort Netzstrom fließt. Größer = weniger Netzbezug, aber langsameres Laden. Gilt nicht, solange der Akku-Zuschuss aktiv ist.'},
  'charging.battery_hysteresis': {t: 'Der Batterievorrang endet bei der SoC-Schwelle und beginnt erst wieder, wenn der SoC um diesen Wert darunter fällt. Beispiel Schwelle 90 %, Hysterese 3 %: Vorrang aus ab 90 %, wieder an unter 87 %.'},
  'charging.default_mode': {t: 'Modus nach der ersten Installation, bis Loxone einen setzt.'},
  'charging.default_min_current': {t: 'Strom im Modus „Min. Ladeleistung“, bis Loxone einen anderen Wert schickt.'},
  'charging.default_manual_current': {t: 'Strom im Modus „Manuell“, bis Loxone einen anderen Wert schickt.'},
  'charging.battery_priority': {t: 'An: Die BYD wird zuerst bis zur SoC-Schwelle geladen, erst danach bekommt das Auto ihren Anteil.'},
  'charging.battery_boost_soc': {t: 'Startwert: ab diesem Ladestand des Heimspeichers darf er der Wallbox bis zum Zuschuss aushelfen, damit die nächste Ampere-Stufe kommt statt einzuspeisen.'},
  'charging.tolerance_w': {t: 'Nur bei Quelle „Empfehlung des Energiemanagers“: so viel darf die Wallbox über der Loxone-Empfehlung liegen, um die nächste Ampere-Stufe zu erreichen. Ab der Zuschuss-Schwelle gilt stattdessen der Akku-Zuschuss als erhöhter Spielraum.'},
  'charging.battery_boost_w': {t: 'Startwert: so viel darf der Heimspeicher höchstens dazugeben (eine Ampere-Stufe 3-phasig ≈ 690 W). 0 = aus.'},
  'charging.battery_soc_threshold': {t: 'Ab diesem Ladestand der BYD darf das Auto die Ladeleistung der Batterie mitnutzen (80–100 %).'},
  'charging.phases': {t: '„automatisch“ lässt den Regler zwischen 1 und 3 Phasen wählen. Fest 1 oder 3 z. B. für Tests.'},
  'control.loop_s': {t: 'So oft rechnet der Regler neu.'},
  'control.average_s': {t: 'Der Überschuss wird über diese Zeit gemittelt. Kurze Spitzen und Wolken lösen dadurch nichts aus.'},
  'control.send_interval_s': {t: 'Ein höherer Ladestrom wird höchstens so oft an Easee geschickt (Schutz vor Sperre durch Easee). Ein niedrigerer geht immer sofort raus.'},
  'control.start_delay_s': {label: 'Laden starten, wenn genug Überschuss so lange anliegt (s)', t: '„Genug“ heißt: reicht für den Mindeststrom 1-phasig (ca. 1,4 kW). 180 s = 3 min.'},
  'control.stop_delay_s': {label: 'Laden pausieren, wenn Überschuss so lange fehlt (s)', t: 'Nur im Modus PV-Überschuss. Bei „Min. Ladeleistung“ lädt es mit Mindeststrom weiter. 300 s = 5 min.'},
  'control.start_boost_s': {label: 'Startschub: jede Ladung mit vollem Strom beginnen, höchstens (s)', t: 'Der Skoda startet mit 6 A oft sehr langsam, mit vollem Strom sofort. Der Regler schickt deshalb beim Start den Höchststrom, bis das Auto 30 s lädt, und regelt dann herunter. 0 = aus. 180 s = 3 min.'},
  'control.restart_lock_s': {label: 'Nach einer Pause frühestens wieder starten nach (s)', t: 'Schützt Auto und Schütz vor ständigem Ein/Aus. 300 s = 5 min.'},
  'control.to_3phase_w': {label: 'Auf 3 Phasen wechseln ab Überschuss (W)', t: 'Standard 4.400 W = 3 × 6 A × 230 V (4.140 W) plus Reserve. Darunter reicht der Überschuss nicht für 3-phasiges Laden.'},
  'control.to_3phase_delay_s': {label: '… wenn der Überschuss so lange darüber liegt (s)', t: 'Der Überschuss muss diese Zeit am Stück über dem Wert links liegen. 600 s = 10 min. Verhindert Umschalten bei kurzer Sonne.'},
  'control.to_1phase_w': {label: 'Zurück auf 1 Phase unter Überschuss (W)', t: 'Kleiner als der Wert für 1 → 3. Der Abstand ist die Hysterese, damit nicht ständig hin und her geschaltet wird.'},
  'control.to_1phase_delay_s': {label: '… wenn der Überschuss so lange darunter liegt (s)', t: 'Der Überschuss muss diese Zeit am Stück unter dem Wert links liegen. 300 s = 5 min.'},
  'control.phase_switch_lock_s': {label: 'Nach einer Umschaltung so lange keine weitere (s)', t: '900 s = 15 min Sperre nach jedem Wechsel.'},
  'control.phase_switch_max_day': {label: 'Höchstens so viele Umschaltungen pro Tag', t: 'Danach bleibt die aktuelle Phasenzahl bis Mitternacht.'},
  'control.phase_switch_pause_s': {label: 'Ladepause beim Wechsel 1 → 3 (s)', t: 'Easee schaltet nur über eine Pause zurück auf 3 Phasen. So lange ruht die Ladung, dann geht es mit 6 A weiter.'},
  'sources.stale_after_s': {t: 'Kommt so lange kein neuer Netzwert, rechnet das Plugin keinen Überschuss mehr (lädt lieber langsamer als falsch).'},
  'mqtt.topic_prefix': {t: 'Anfang aller Topics des Plugins. Nur ändern, wenn nötig – die Loxone-Vorlagen nutzen ihn.'},
  'mqtt.client_id': {t: 'Name des Plugins am Broker. Muss eindeutig sein.'},
};
function applyHelp() {
  document.querySelectorAll('[data-path]').forEach(el => {
    const h = HELP[el.dataset.path];
    if (!h) return;
    const f = el.closest('.field');
    if (!f) return;
    if (h.label) { const l = f.querySelector('label'); if (l) l.textContent = h.label; }
    if (!f.querySelector('.hint.help')) { const d = document.createElement('div'); d.className = 'hint help'; d.textContent = h.t; f.appendChild(d); }
  });
}

// ── Start ─────────────────────────────────────────────────────────────
(async function init() {
  byId('ui-build').textContent = UI_BUILD;
  renderModeButtons();
  renderSourceCards();
  applyHelp();
  await loadConfig();
  if (location.hash.length > 1) showPage(location.hash.slice(1));
  window.addEventListener('hashchange', () => { if (location.hash.length > 1) showPage(location.hash.slice(1)); });
  await pollLive();
  setInterval(pollLive, 5000);
  setInterval(() => { if (byId('page-log').classList.contains('active')) pollLogs(); }, 5000);
})();
</script>
HTML

LoxBerry::Web::lbfooter();
