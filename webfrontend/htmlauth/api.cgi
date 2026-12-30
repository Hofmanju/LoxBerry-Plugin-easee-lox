#!/usr/bin/perl
# Easee-Lox API - JSON-Aktionen fuer die Weboberflaeche (index.cgi).
# Grundgeruest aus EaseeMQTT v0.1.12 (MIT, Sascha Ludwig): url_param()-
# Routing, eigenes applog(), run_capture() fuer jeden Kindprozess,
# Passwort-Verschluesselung ueber das Go-Programm. Neu: Login-Test speichert
# sofort, Live-Werte, MQTT-Topics durchsuchen, Modus setzen.
use LoxBerry::System;
use LoxBerry::Web;
use CGI;
use JSON::PP;
use strict;
use warnings;

my $cgi = CGI->new;

my $cfgfile   = "$lbpconfigdir/config.json";
my $livefile  = "$lbplogdir/live.json";
my $svclog    = "$lbplogdir/easeelox.log";
# Seit 0.3.24 dauerhaft im Datenordner (14 Tage), vorher im Log-Ordner.
my $decisions = -f "$lbpdatadir/decisions.log" ? "$lbpdatadir/decisions.log" : "$lbplogdir/decisions.log";
my $SERVICE   = 'easeelox.service';
my $BIN       = "$lbpbindir/easeelox";

print $cgi->header(-type => 'application/json', -charset => 'utf-8', 'Cache-Control' => 'no-store');

# -- Hilfen ------------------------------------------------------------------

sub run_capture {
    my (@cmd) = @_;
    my $capfile = "/tmp/easeelox_run_$$.out";
    open(my $oldout, '>&', \*STDOUT) or return (system(@cmd), '');
    open(my $olderr, '>&', \*STDERR) or return (system(@cmd), '');
    open(STDOUT, '>', $capfile) or return (system(@cmd), '');
    open(STDERR, '>&', \*STDOUT);
    my $rc = system(@cmd);
    open(STDOUT, '>&', $oldout);
    open(STDERR, '>&', $olderr);
    close $oldout; close $olderr;
    my $output = '';
    if (open(my $cf, '<', $capfile)) { local $/; $output = <$cf>; close $cf; }
    unlink $capfile;
    return ($rc, $output);
}

# Wie run_capture(), schickt aber $stdin_text auf STDIN - damit Passwoerter
# nie als Kommandozeilenargument in der Prozessliste stehen.
sub run_capture_stdin {
    my ($cmd_ref, $stdin_text) = @_;
    my @cmd = @$cmd_ref;
    my $infile = "/tmp/easeelox_stdin_$$.tmp";
    open(my $ifh, '>', $infile) or return (1, '');
    chmod 0600, $infile;
    print $ifh $stdin_text;
    close $ifh;
    my $capfile = "/tmp/easeelox_run_$$.out";
    open(my $oldin, '<&', \*STDIN) or do { unlink $infile; return (1, ''); };
    open(my $oldout, '>&', \*STDOUT) or do { unlink $infile; return (1, ''); };
    open(my $olderr, '>&', \*STDERR) or do { unlink $infile; return (1, ''); };
    open(STDIN, '<', $infile) or do { unlink $infile; return (1, ''); };
    open(STDOUT, '>', $capfile) or do { unlink $infile; return (1, ''); };
    open(STDERR, '>&', \*STDOUT);
    my $rc = system(@cmd);
    open(STDIN, '<&', $oldin);
    open(STDOUT, '>&', $oldout);
    open(STDERR, '>&', $olderr);
    close $oldin; close $oldout; close $olderr;
    my $output = '';
    if (open(my $cf, '<', $capfile)) { local $/; $output = <$cf>; close $cf; }
    unlink $capfile;
    unlink $infile;
    return ($rc, $output);
}

sub applog {
    my ($msg) = @_;
    my @t = localtime();
    my $ts = sprintf('%04d-%02d-%02d %02d:%02d:%02d', $t[5]+1900, $t[4]+1, $t[3], $t[2], $t[1], $t[0]);
    if (open(my $fh, '>>:encoding(UTF-8)', "$lbplogdir/api.log")) {
        print $fh "[$ts] $msg\n";
        close $fh;
    }
}

sub out { print JSON::PP->new->utf8->canonical->encode($_[0]); exit 0; }
sub err { my ($msg) = @_; applog($msg); out({ error => $msg }); }

sub read_file {
    my ($file) = @_;
    return undef unless -f $file;
    local $/;
    open(my $fh, '<', $file) or return undef;
    my $text = <$fh>;
    close $fh;
    return $text;
}

sub read_json_file {
    my ($file) = @_;
    my $text = read_file($file);
    return undef unless defined $text;
    return eval { JSON::PP->new->utf8->decode($text) };
}

sub tail_log {
    my ($file, $n) = @_;
    return '' unless -f $file;
    open(my $fh, '<:encoding(UTF-8)', $file) or return '';
    my @lines = <$fh>;
    close $fh;
    my $start = @lines > $n ? @lines - $n : 0;
    return join('', @lines[$start .. $#lines]);
}

# Passwoerter/Tokens vor dem Loggen durch *** ersetzen.
sub redact_for_log {
    my ($data) = @_;
    if (ref($data) eq 'HASH') {
        my %out;
        for my $k (keys %$data) {
            $out{$k} = ($k =~ /pass|secret|token/i) ? '***' : redact_for_log($data->{$k});
        }
        return \%out;
    }
    return [ map { redact_for_log($_) } @$data ] if ref($data) eq 'ARRAY';
    return $data;
}

sub read_json_body {
    my $raw = $cgi->param('POSTDATA');
    if (!defined($raw) || $raw eq '') { local $/; $raw = <STDIN>; }
    return {} unless $raw;
    my $data = eval { JSON::PP->new->utf8->decode($raw) };
    if (!$data) { applog("JSON-Parse-Fehler im Request-Body: $@"); return {}; }
    applog("Body: " . JSON::PP->new->utf8->canonical->encode(redact_for_log($data)));
    return $data;
}

# -- LoxBerry-MQTT-Broker (general.json) ------------------------------------
sub mqtt_broker_conn {
    my $home = $ENV{LBHOMEDIR} || '/opt/loxberry';
    my $general = read_json_file("$home/config/system/general.json") || {};
    my $m = $general->{Mqtt} || {};
    return undef unless $m->{Brokerhost};
    return {
        host => $m->{Brokerhost},
        port => $m->{Brokerport} || 1883,
        user => $m->{Brokeruser} || '',
        pass => $m->{Brokerpass} || '',
    };
}

# -- Miniserver aus den LoxBerry-Einstellungen ------------------------------
sub loxberry_miniservers {
    my %ms = eval { LoxBerry::System::get_miniservers() };
    return \%ms;
}

sub ms_numbers { my ($mss) = @_; return sort { $a <=> $b } grep { /^\d+$/ } keys %$mss; }

# Bei "aus LoxBerry uebernehmen" Adresse und Zugang frisch eintragen.
sub apply_loxberry_ms {
    my ($c) = @_;
    return unless $c->{loxone}{use_loxberry};
    my $ms = loxberry_miniservers()->{ $c->{loxone}{ms_no} || 1 } or return;
    $c->{loxone}{host} = $ms->{IPAddress} // '';
    $c->{loxone}{port} = ($ms->{Port} || 80) + 0;
    $c->{loxone}{username} = $ms->{Admin_RAW} // $ms->{Admin} // '';
    $c->{loxone}{password} = encrypt_secret($ms->{Pass_RAW} // $ms->{Pass} // '');
}

# -- Verschluesselung ueber das Go-Programm (AES-256-GCM, secret.key) -------
sub crypto_call {
    my ($subcmd, $stdin_text) = @_;
    my ($rc, $out) = run_capture_stdin([$BIN, $subcmd, $cfgfile], $stdin_text);
    return undef if $rc != 0;
    $out =~ s/\r?\n\z//;
    return $out;
}

sub encrypt_secret {
    my ($plain) = @_;
    return '' unless length($plain // '');
    my $enc = crypto_call('encrypt', $plain);
    err('Verschluesselung fehlgeschlagen - ist das Plugin korrekt installiert?') unless defined($enc);
    return $enc;
}

sub decrypt_secret {
    my ($stored) = @_;
    return '' unless length($stored // '');
    my $plain = crypto_call('decrypt', $stored);
    return defined($plain) ? $plain : $stored;
}

# -- config.json ------------------------------------------------------------
# Startwerte liefert das Go-Programm selbst ("easeelox defaults"), damit sie
# nur an einer Stelle gepflegt werden. Rueckfall: config.json.default.
sub defaults {
    my ($rc, $out) = run_capture($BIN, 'defaults');
    my $d = $rc == 0 ? eval { JSON::PP->new->utf8->decode($out) } : undef;
    $d ||= read_json_file("$lbpconfigdir/config.json.default");
    return $d || {};
}

# Rekursives Zusammenfuehren: Werte aus $over ueberschreiben $base.
sub deep_merge {
    my ($base, $over) = @_;
    return $over unless ref($base) eq 'HASH' && ref($over) eq 'HASH';
    my %out = %$base;
    for my $k (keys %$over) {
        $out{$k} = (ref($base->{$k}) eq 'HASH' && ref($over->{$k}) eq 'HASH')
            ? deep_merge($base->{$k}, $over->{$k}) : $over->{$k};
    }
    return \%out;
}

sub load_config {
    my $stored = read_json_file($cfgfile) || {};
    return deep_merge(defaults(), $stored);
}

sub write_config {
    my ($c) = @_;
    my $tmp = "$cfgfile.tmp.$$";
    open(my $fh, '>', $tmp) or err("Konnte config.json nicht schreiben: $!");
    print $fh JSON::PP->new->utf8->pretty->canonical->encode($c);
    close $fh;
    rename($tmp, $cfgfile) or err("Konnte config.json nicht schreiben: $!");
}

# Bei lokalem Broker Host/Port/Zugang immer frisch aus general.json holen.
sub apply_local_broker {
    my ($c) = @_;
    return unless $c->{mqtt}{use_local_broker};
    my $b = mqtt_broker_conn() or return;
    $c->{mqtt}{host} = $b->{host};
    $c->{mqtt}{port} = $b->{port} + 0;
    $c->{mqtt}{username} = $b->{user};
    $c->{mqtt}{password} = encrypt_secret($b->{pass});
}

sub save_config {
    my ($body) = @_;
    my $existing = load_config();
    my $c = deep_merge($existing, $body);

    # Leeres Passwortfeld = unveraendert lassen (Passwoerter gehen nie an den
    # Browser zurueck), sonst neu verschluesseln.
    if (length($body->{easee}{password} // '')) {
        $c->{easee}{password} = encrypt_secret($body->{easee}{password});
    } else {
        $c->{easee}{password} = $existing->{easee}{password} // '';
    }
    if ($c->{mqtt}{use_local_broker}) {
        apply_local_broker($c);
    } elsif (length($body->{mqtt}{password} // '')) {
        $c->{mqtt}{password} = encrypt_secret($body->{mqtt}{password});
    } else {
        $c->{mqtt}{password} = $existing->{mqtt}{password} // '';
    }
    if ($c->{loxone}{use_loxberry}) {
        apply_loxberry_ms($c);
    } elsif (length($body->{loxone}{password} // '')) {
        $c->{loxone}{password} = encrypt_secret($body->{loxone}{password});
    } else {
        $c->{loxone}{password} = $existing->{loxone}{password} // '';
    }
    delete $c->{loxone}{password_set};
    delete $c->{$_} for qw(local_broker_info miniservers);
    delete $c->{easee}{password_set};
    delete $c->{mqtt}{password_set};
    write_config($c);
    return $c;
}

sub restart_service {
    my (undef, $out) = run_capture('sudo', '-n', 'systemctl', 'restart', $SERVICE);
    return $out;
}

sub svc_status {
    my (undef, $active) = run_capture('systemctl', 'is-active', $SERVICE);
    chomp $active;
    my (undef, $pid) = run_capture('systemctl', 'show', '--property', 'MainPID', '--value', $SERVICE);
    chomp $pid;
    undef $pid if !$pid || $pid eq '0' || $active ne 'active';
    return { running => ($active eq 'active') ? JSON::PP::true : JSON::PP::false, pid => $pid, status => $active };
}

# -- Easee-Login (unabhaengig vom laufenden Dienst) --------------------------
sub curl_json {
    my ($method, $url, $body, $bearer) = @_;
    my @cmd = ('curl', '-fsS', '--max-time', '10', '-X', $method);
    push @cmd, '-H', "Authorization: Bearer $bearer" if $bearer;
    my $bodyfile;
    if ($body) {
        $bodyfile = "/tmp/easeelox_post_$$.json";
        open(my $fh, '>', $bodyfile) or return (1, '');
        chmod 0600, $bodyfile;
        print $fh JSON::PP->new->utf8->encode($body);
        close $fh;
        push @cmd, '-H', 'Content-Type: application/json', '--data', "\@$bodyfile";
    }
    push @cmd, $url;
    my ($rc, $out) = run_capture(@cmd);
    unlink $bodyfile if $bodyfile;
    return ($rc, $out);
}

sub easee_login {
    my ($username, $password) = @_;
    return (0, undef, 'Benutzername/Passwort fehlt') unless $username && $password;
    my ($rc, $out) = curl_json('POST', 'https://api.easee.com/api/accounts/login',
        { userName => $username, password => $password });
    return (0, undef, 'Easee-Login fehlgeschlagen (Zugangsdaten oder Netzwerk)') if $rc != 0;
    my $data = eval { JSON::PP->new->utf8->decode($out) };
    return (0, undef, 'Easee-Antwort nicht lesbar') unless $data && $data->{accessToken};
    return (1, $data->{accessToken}, undef);
}

sub fetch_easee_chargers {
    my ($token) = @_;
    my ($rc, $out) = curl_json('GET', 'https://api.easee.com/api/chargers', undef, $token);
    return (0, undef, 'Wallboxen konnten nicht abgerufen werden') if $rc != 0;
    my $list = eval { JSON::PP->new->utf8->decode($out) };
    return (0, undef, 'Antwort der Easee-API nicht lesbar') unless ref($list) eq 'ARRAY';
    my @out;
    for my $item (@$list) {
        my $id = $item->{id} // $item->{chargerId};
        next unless $id;
        push @out, { id => $id, name => $item->{name} || $id };
    }
    return (1, \@out, undef);
}

# -- MQTT ueber mosquitto_pub/mosquitto_sub ----------------------------------
sub mqtt_args {
    my $c = load_config();
    my $m = $c->{mqtt};
    if ($m->{use_local_broker} || !$m->{host}) {
        if (my $b = mqtt_broker_conn()) {
            return ('-h', $b->{host}, '-p', $b->{port},
                    length($b->{user}) ? ('-u', $b->{user}) : (),
                    length($b->{pass}) ? ('-P', $b->{pass}) : ());
        }
    }
    return () unless $m->{host};
    my $pass = decrypt_secret($m->{password});
    return ('-h', $m->{host}, '-p', $m->{port} || 1883,
            length($m->{username} // '') ? ('-u', $m->{username}) : (),
            length($pass) ? ('-P', $pass) : ());
}

# -- Dispatch ----------------------------------------------------------------
my $action = $cgi->url_param('action') // '';
my $method = $ENV{REQUEST_METHOD} // 'GET';
applog("Request: action=$action method=$method") unless $action =~ /^(live|service_status)$/;

if ($action eq 'config') {
    if ($method eq 'POST') {
        save_config(read_json_body());
        restart_service();
        applog('Konfiguration gespeichert, Dienst neu gestartet');
        out({ ok => JSON::PP::true });
    }
    my $c = load_config();
    my $b = mqtt_broker_conn();
    $c->{local_broker_info} = $b ? "$b->{host}:$b->{port}" : '';
    $c->{easee}{password_set} = length($c->{easee}{password} // '') ? JSON::PP::true : JSON::PP::false;
    $c->{mqtt}{password_set}  = length($c->{mqtt}{password} // '') ? JSON::PP::true : JSON::PP::false;
    $c->{loxone}{password_set} = length($c->{loxone}{password} // '') ? JSON::PP::true : JSON::PP::false;
    $c->{easee}{password} = '';
    $c->{mqtt}{password}  = '';
    $c->{loxone}{password} = '';
    my $mss = loxberry_miniservers();
    $c->{miniservers} = [ map { +{ no => $_ + 0, name => $mss->{$_}{Name} // '', host => $mss->{$_}{IPAddress} // '' } } ms_numbers($mss) ];
    out($c);
}
elsif ($action eq 'easee_test') {
    # Login-Test. Bei Erfolg werden die Zugangsdaten SOFORT gespeichert (Lehre
    # aus EaseeMQTT: dort blieb ein erfolgreicher Test ungespeichert). Hat das
    # Konto genau eine Wallbox und ist noch keine gewaehlt, wird sie
    # uebernommen.
    my $body = read_json_body();
    my $cfg = load_config();
    my $typed_pass = length($body->{password} // '') ? 1 : 0;
    my $username = length($body->{username} // '') ? $body->{username} : $cfg->{easee}{username};
    my $password = $typed_pass ? $body->{password} : decrypt_secret($cfg->{easee}{password});
    my ($ok, $token, $error) = easee_login($username, $password);
    out({ ok => JSON::PP::false, error => $error }) unless $ok;

    my ($cok, $chargers, $cerror) = fetch_easee_chargers($token);
    my $update = { easee => { username => $username } };
    $update->{easee}{password} = $password if $typed_pass;
    my $picked;
    if ($cok && @$chargers == 1 && !$cfg->{easee}{charger_id}) {
        $picked = $chargers->[0];
        $update->{easee}{charger_id} = $picked->{id};
        $update->{easee}{charger_name} = $picked->{name};
    }
    save_config($update);
    restart_service();
    applog('Login-Test erfolgreich, Zugangsdaten gespeichert');
    out({
        ok => JSON::PP::true, saved => JSON::PP::true,
        chargers => $cok ? $chargers : [], chargers_error => $cok ? undef : $cerror,
        picked => $picked,
    });
}
elsif ($action eq 'live') {
    my $live = read_json_file($livefile);
    my $age;
    $age = time() - (stat($livefile))[9] if -f $livefile;
    out({ live => $live, age_s => $age, service => svc_status() });
}
elsif ($action eq 'set') {
    # Einstellung wie von Loxone setzen: retained auf <prefix>set/<name>, damit
    # auch nach einem Neustart dieselbe Vorgabe gilt.
    my $body = read_json_body();
    my $name = $body->{name} // '';
    my $value = $body->{value} // '';
    err('Unbekannte Einstellung') unless $name =~ /^(mode|min_current|manual_current|battery_priority|battery_soc_threshold|battery_boost_soc|battery_boost_w|tolerance_w|phases|allow|target_soc|target_time)$/;
    if ($name eq 'target_time') {
        err('Uhrzeit wie 07:30 angeben') unless $value =~ /^\d{1,2}:\d{2}$/;
    } else {
        err('Wert muss eine Zahl sein') unless $value =~ /^\d{1,4}$/;
    }
    my @args = mqtt_args();
    err('Kein MQTT-Broker eingestellt') unless @args;
    my $prefix = load_config()->{mqtt}{topic_prefix} || 'easeelox/';
    my ($rc, $o) = run_capture('mosquitto_pub', @args, '-r', '-q', '1', '-t', "${prefix}set/$name", '-m', $value);
    err("mosquitto_pub fehlgeschlagen: $o") if $rc != 0;
    out({ ok => JSON::PP::true });
}
elsif ($action eq 'phasetest') {
    # Phasentest von Hand: NICHT retained, damit ein Neustart ihn nie erneut
    # ausfuehrt. Der Dienst schickt den Befehl auch im Trockenlauf an die Box.
    my $body = read_json_body();
    my $cmd = $body->{cmd} // '';
    err('Unbekannter Testbefehl') unless $cmd =~ /^(current:\d{1,2}|phases:[13])$/;
    my @args = mqtt_args();
    err('Kein MQTT-Broker eingestellt') unless @args;
    my $prefix = load_config()->{mqtt}{topic_prefix} || 'easeelox/';
    my ($rc, $o) = run_capture('mosquitto_pub', @args, '-q', '1', '-t', "${prefix}cmd/phasetest", '-m', $cmd);
    err("mosquitto_pub fehlgeschlagen: $o") if $rc != 0;
    out({ ok => JSON::PP::true });
}
elsif ($action eq 'dashboard_public') {
    # Dashboard ohne Anmeldung freigeben/sperren. Nur config.json schreiben,
    # der Dienst braucht dafuer keinen Neustart.
    err('Nur per POST') unless $method eq 'POST';
    my $body = read_json_body();
    my $on = $body->{on} // '';
    err('Erlaubt sind 0 oder 1') unless $on =~ /^[01]$/;
    my $c = load_config();
    $c->{dashboard}{public} = $on ? JSON::PP::true : JSON::PP::false;
    write_config($c);
    applog('Dashboard ohne Anmeldung: ' . ($on ? 'freigegeben' : 'gesperrt'));
    out({ ok => JSON::PP::true });
}
elsif ($action eq 'testsurplus') {
    # Testueberschuss: NICHT retained, der Dienst begrenzt ihn auf 15 min.
    my $body = read_json_body();
    my $w = $body->{w} // '';
    err('Erlaubt sind 0 oder 500 bis 11000 W') unless $w =~ /^\d{1,5}$/ && ($w == 0 || ($w >= 500 && $w <= 11000));
    my @args = mqtt_args();
    err('Kein MQTT-Broker eingestellt') unless @args;
    my $prefix = load_config()->{mqtt}{topic_prefix} || 'easeelox/';
    my ($rc, $o) = run_capture('mosquitto_pub', @args, '-q', '1', '-t', "${prefix}cmd/test_surplus", '-m', $w);
    err("mosquitto_pub fehlgeschlagen: $o") if $rc != 0;
    out({ ok => JSON::PP::true });
}
elsif ($action eq 'mqtt_browse') {
    # Alle Topics einige Sekunden mitlesen (retained Werte kommen sofort) -
    # zum Finden der smartmeter-ng-/BYD-Topics auf der Seite Quellen.
    my $secs = $cgi->url_param('seconds') // 4;
    $secs = 4 unless $secs =~ /^\d+$/ && $secs >= 1 && $secs <= 15;
    my @args = mqtt_args();
    err('Kein MQTT-Broker eingestellt') unless @args;
    # -F '%t\t%x': Topic und Payload als Hex, je Nachricht genau eine Zeile -
    # so zerlegen mehrzeilige Payloads die Ausgabe nicht.
    my ($rc, $o) = run_capture('mosquitto_sub', @args, '-t', '#', '-W', $secs, '-C', '5000', '-F', '%t\t%x');
    err('mosquitto_sub nicht gefunden (Paket mosquitto-clients)') if $rc == -1;
    my %seen;
    for my $line (split /\n/, $o) {
        my ($topic, $hex) = split /\t/, $line, 2;
        next unless defined $hex && length $topic && $hex =~ /^[0-9a-fA-F]*$/;
        my $bytes = pack('H*', length($hex) > 600 ? substr($hex, 0, 600) : $hex);
        my $text = eval { my $t = $bytes; utf8::decode($t) ? $t : $bytes } // '';
        $text =~ s/[\x00-\x08\x0b-\x1f]/?/g;
        $text .= ' ...' if length($hex) > 600;
        $seen{$topic} = $text;
    }
    # Exit-Code 27 = Zeitlimit von -W erreicht, das ist hier der Normalfall.
    if (!%seen && $rc != 0 && ($rc >> 8) != 27) {
        $o =~ s/\s+$//;
        err('MQTT-Broker nicht erreichbar: ' . substr($o, 0, 200));
    }
    out({ topics => [ map { { topic => $_, payload => $seen{$_} } } sort keys %seen ] });
}
elsif ($action eq 'service_status') {
    my $s = svc_status();
    $s->{log} = tail_log($svclog, 200);
    out($s);
}
elsif ($action eq 'service_restart') {
    applog("Neustart von $SERVICE angefordert");
    my $o = restart_service();
    out({ ok => JSON::PP::true, output => $o });
}
elsif ($action eq 'decisions') {
    my $n = ($cgi->url_param('lines') // '') =~ /^(\d{1,5})$/ ? $1 : 300;
    out({ log => tail_log($decisions, $n) });
}
elsif ($action eq 'api_log') {
    out({ log => tail_log("$lbplogdir/api.log", 150) });
}
else {
    err('Unbekannte Aktion');
}
