<?php
// Messwerte fuer das Dashboard ohne Anmeldung.
require_once __DIR__ . "/dashboard_common.php";
if (!ed_public_enabled()) {
    http_response_code(403);
    header("Content-Type: application/json; charset=utf-8");
    header("Cache-Control: no-store");
    echo '{"ok":false,"disabled":true}';
    exit;
}
ed_send_data();
