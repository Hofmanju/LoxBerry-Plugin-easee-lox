<?php
// Wallbox-Dashboard ohne Anmeldung: nur Anzeige, nur wenn freigegeben
// (Plugin-Oberflaeche, Seite Dashboard).
require_once __DIR__ . "/dashboard_common.php";
if (!ed_public_enabled()) {
    http_response_code(403);
    header("X-Robots-Tag: noindex, nofollow");
    echo "<!DOCTYPE html><html lang='de'><head><meta charset='utf-8'><meta name='viewport' content='width=device-width,initial-scale=1'><title>Wallbox</title></head>"
       . "<body style='font-family:-apple-system,Helvetica,Arial,sans-serif;background:#0c1720;color:#eaf1f5;padding:30px'>"
       . "<h2 style='font-weight:500'>Wallbox</h2><p>Das Dashboard ohne Anmeldung ist ausgeschaltet.</p>"
       . "<p style='color:#9db0bd'>Einschalten im LoxBerry unter Plugins → Easee-Lox → Dashboard.</p></body></html>";
    exit;
}
ed_send_page("assets", "data.php");
