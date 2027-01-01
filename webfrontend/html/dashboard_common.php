<?php
// Gemeinsame Datenquelle des Wallbox-Dashboards (mit und ohne Anmeldung).
// Gibt nur die hier einzeln aufgezaehlten Messwerte und Zustaende weiter:
// keine Zugangsdaten, keine Charger-ID, keine Topics, keine Fehlertexte.
// Hier wird nur gelesen, nie etwas gesetzt.

function ed_dir($env, $placeholder, $sub) {
    if (getenv($env)) return getenv($env);
    // Den Platzhalter setzt der LoxBerry-Installer ein; sonst ableiten.
    if (strpos($placeholder, "REPLACE") !== 0) return $placeholder;
    $home = getenv("LBHOMEDIR") ?: "/opt/loxberry";
    return "$home/$sub/plugins/" . basename(__DIR__);
}

function ed_json($file) {
    $d = is_readable($file) ? json_decode(file_get_contents($file), true) : null;
    return is_array($d) ? $d : [];
}

function ed_public_enabled() {
    $cfg = ed_json(ed_dir("ED_CFGDIR", "REPLACELBPCONFIGDIR", "config") . "/config.json");
    return ($cfg["dashboard"]["public"] ?? false) === true;
}

function ed_num($v) {
    return is_numeric($v) ? $v + 0 : null;
}

function ed_data() {
    $file = ed_dir("ED_LOGDIR", "REPLACELBPLOGDIR", "log") . "/live.json";
    $l = ed_json($file);
    if (!$l) return ["ok" => false];
    $st = $l["state"] ?? [];
    $box = $l["box"] ?? [];
    $ctl = $l["control"] ?? [];
    $plan = $l["plan"] ?? [];
    $sp = $l["surplus"] ?? [];
    $n = function ($k) use ($st) { return ed_num($st[$k] ?? null); };
    $t = function ($k) use ($st) { return (string)($st[$k] ?? ""); };

    // Spannungen L1-L3 gegen N und Alter der Stroeme aus den Rohwerten.
    $volt = [null, null, null];
    $seen = 0;
    foreach ($l["raw"] ?? [] as $r) {
        $id = $r["id"] ?? 0;
        if ($id >= 194 && $id <= 196) {
            $u = ed_num($r["value"] ?? null);
            if ($u !== null && $u > 100 && $u < 300) $volt[$id - 194] = $u;
        }
        if ($id >= 183 && $id <= 185) $seen = max($seen, (int)strtotime($r["time"] ?? ""));
    }
    $sent = $ctl["sent"] ?? [];
    $sentAt = strtotime($sent["at"] ?? "") ?: 0;
    $warning = $t("warning");
    $en = $l["energy"] ?? null;
    if (is_array($en)) {
        // Hinweis nur, solange im laufenden Jahr Ladungen fehlen koennen.
        $since = (string)($en["since"] ?? "");
        $energy = ["since" => $since > date("Y") . "-01-01" ? date("d.m.Y", (int)strtotime($since)) : ""];
        foreach (["day", "week", "month", "year"] as $k) $energy[$k] = ed_num($en[$k] ?? null);
    }
    return [
        "ok" => true,
        "age" => max(0, time() - (int)filemtime($file)),
        "time" => date("H:i:s", (int)filemtime($file)),
        "cloud" => ($l["signalr"] ?? "") === "connected",
        "mode" => $t("mode_name"),
        "mode_no" => $n("mode"),
        "status" => $t("status"),
        "status_code" => $n("status_code"),
        "connected" => isset($st["car_connected"]) ? $st["car_connected"] === "1" : null,
        "allowed" => $t("allow") !== "0",
        "power_w" => $n("power_w"),
        "phases" => $n("phases"),
        "currents" => array_map("ed_num", array_slice((array)($box["currents"] ?? []), 0, 3)),
        "currents_time" => $seen > 0 ? date("H:i", $seen) : "",
        "limits" => array_map("ed_num", array_slice((array)($box["circuit_dynamic"] ?? []), 0, 3)),
        "limit_box" => ed_num($box["charger_dynamic"] ?? null),
        "max_a" => ed_num($box["max_current"] ?? null),
        "voltages" => $volt,
        "grid_w" => $n("grid_w"),
        "battery_w" => $n("battery_w"),
        "battery_soc" => $n("battery_soc"),
        "surplus_w" => $n("surplus_w"),
        "surplus_held" => !empty($sp["held"]),
        "test_surplus" => (float)($st["test_surplus_w"] ?? 0) > 0,
        "car_soc" => $n("car_soc"),
        "session_kwh" => $n("session_kwh"),
        "session_pv" => $n("session_pv_share"),
        "energy" => $energy ?? null,
        "switches" => $n("phase_switches_today"),
        "control" => (string)($ctl["mode"] ?? ""),
        "charge" => !empty($ctl["target"]["charge"]),
        "target_a" => ed_num($ctl["target"]["current_a"] ?? null),
        "target_phases" => ed_num($ctl["target"]["phases"] ?? null),
        "reason" => $t("control_reason"),
        "warning" => $warning === "-" ? "" : $warning,
        "sent" => empty($sent["known"]) ? null : [
            "a" => ed_num($sent["amps"] ?? null),
            "phases" => ed_num($sent["phases"] ?? null),
            "time" => $sentAt > 0 ? date("H:i:s", $sentAt) : "",
            "failed" => !empty($sent["error"]),
        ],
        "plan" => [
            "state" => (string)($plan["state"] ?? ""),
            "soc" => ed_num($plan["soc"] ?? null),
            "at" => (string)($plan["at"] ?? ""),
            "start" => (string)($plan["start"] ?? ""),
            "in_min" => ed_num($plan["start_in_min"] ?? null),
        ],
    ];
}

// Ladeverlauf: Abschnitte [Beginn, Watt, Phasen] fuer das Diagramm. Erlaubt
// sind nur die vier Zeitraeume; laengere fassen die 30-s-Werte zusammen.
function ed_history($hours) {
    $steps = ["1" => 30, "6" => 60, "12" => 120, "24" => 240];
    if (!is_string($hours) || !isset($steps[$hours])) $hours = "6";
    $f = ed_json(ed_dir("ED_LOGDIR", "REPLACELBPLOGDIR", "log") . "/history.json");
    $step = $steps[$hours];
    $raw = (int)($f["step"] ?? 30);
    $now = time();
    // Ganze Abschnitte, damit sich die Balken beim Nachladen nicht verschieben.
    $to = $now - $now % $step + $step;
    $from = $to - (int)$hours * 3600;
    $sum = [];
    $kwh = [1 => 0.0, 3 => 0.0];
    foreach ($f["points"] ?? [] as $p) {
        if (!is_array($p) || count($p) < 3 || $p[0] < $from || $p[0] >= $to) continue;
        $k = (int)$p[0] - (int)$p[0] % $step;
        $w = (int)$p[1];
        $ph = (int)$p[2];
        if (!isset($sum[$k])) $sum[$k] = [0, 0, []];
        $sum[$k][0] += $w;
        $sum[$k][1]++;
        if ($ph > 0) {
            $sum[$k][2][$ph] = ($sum[$k][2][$ph] ?? 0) + $w;
            $kwh[$ph === 1 ? 1 : 3] += $w * $raw / 3600000;
        }
    }
    ksort($sum);
    $points = [];
    foreach ($sum as $k => $s) {
        arsort($s[2]);
        $points[] = [$k, (int)round($s[0] / $s[1]), $s[2] ? (int)key($s[2]) : 0];
    }
    return [
        "ok" => true,
        "hours" => (int)$hours,
        "from" => $from,
        "to" => $to,
        "step" => $step,
        "tz" => (int)date("Z", $now),
        "kwh1" => round($kwh[1], 2),
        "kwh3" => round($kwh[3], 2),
        "points" => $points,
    ];
}

function ed_send_history($hours) {
    header("Content-Type: application/json; charset=utf-8");
    header("Cache-Control: no-store");
    header("X-Robots-Tag: noindex, nofollow");
    echo json_encode(ed_history($hours));
}

function ed_send_data() {
    header("Content-Type: application/json; charset=utf-8");
    header("Cache-Control: no-store");
    header("X-Robots-Tag: noindex, nofollow");
    echo json_encode(ed_data(), JSON_INVALID_UTF8_SUBSTITUTE);
}

function ed_version() {
    // Aendert sich mit jeder Installation, damit Browser neue Dateien laden.
    return (string)max((int)@filemtime(__DIR__ . "/assets/dashboard.js"), (int)@filemtime(__DIR__ . "/assets/dashboard.css"));
}

// Vollbildseite. $assets und $data: Adressen relativ zur aufrufenden Seite.
// $login: Seite hinter der LoxBerry-Anmeldung. Sie gibt sich nicht als Web-App
// aus, denn dort fragt iOS die Anmeldung nicht ab und die Seite bliebe leer.
function ed_send_page($assets, $data, $login = false) {
    header("X-Robots-Tag: noindex, nofollow");
    header("Cache-Control: no-cache");
    $v = ed_version();
    $a = htmlspecialchars($assets, ENT_QUOTES);
    $d = htmlspecialchars(json_encode($data, JSON_UNESCAPED_SLASHES), ENT_NOQUOTES);
    $app = $login ? "" : '<meta name="apple-mobile-web-app-capable" content="yes">'
        . '<meta name="mobile-web-app-capable" content="yes">'
        . '<meta name="apple-mobile-web-app-status-bar-style" content="default">';
    $l = $login ? "true" : "false";
    echo <<<HTML
<!DOCTYPE html>
<html lang="de" class="ed-page"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1,viewport-fit=cover">
<meta name="robots" content="noindex,nofollow">
<meta name="color-scheme" content="light dark">
$app
<meta name="apple-mobile-web-app-title" content="Wallbox">
<meta name="theme-color" content="#f7f7f7" media="(prefers-color-scheme: light)">
<meta name="theme-color" content="#262626" media="(prefers-color-scheme: dark)">
<link rel="apple-touch-icon" href="$a/icon.png">
<link rel="icon" type="image/png" href="$a/icon.png">
<title>Wallbox</title>
<link rel="stylesheet" href="$a/dashboard.css?v=$v">
</head><body>
<div id="ed-app"></div>
<script src="$a/dashboard.js?v=$v"></script>
<script>EASEEDASH.init({el: document.getElementById('ed-app'), url: $d, full: true, login: $l});</script>
</body></html>
HTML;
}
