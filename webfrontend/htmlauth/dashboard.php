<?php
// Wallbox-Dashboard mit LoxBerry-Anmeldung. Seite und Daten kommen aus dem
// oeffentlichen Ordner (gleiche Ansicht), die Anmeldung prueft Apache.
// ?data=1 liefert die Messwerte.
$dir = "REPLACELBPHTMLDIR";
if (stream_resolve_include_path("loxberry_system.php")) {
    require_once "loxberry_system.php";
    if (!empty($lbphtmldir)) $dir = $lbphtmldir;
}
// Rueckfall ohne ersetzten Platzhalter: webfrontend/html/plugins/<Ordner>
if (!is_file("$dir/dashboard_common.php")) $dir = __DIR__ . "/../../../html/plugins/" . basename(__DIR__);
require_once "$dir/dashboard_common.php";
if (isset($_GET["data"])) {
    if (isset($_GET["history"])) ed_send_history($_GET["history"]);
    else ed_send_data();
    exit;
}
$plugin = basename(__DIR__);
ed_send_page(getenv("ED_ASSETS") ?: "/plugins/$plugin/assets", "dashboard.php?data=1", true);
