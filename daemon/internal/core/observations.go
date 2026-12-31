package core

// observationNames ordnet jeder bekannten Easee-Observation-ID einen
// Topic-Namen fuer <prefix>raw/<name> zu. Erzeugt aus ChargerStreamData in
// pyeasee/const.py (nordicopen/pyeasee, MIT): Praefix state_/config_/...
// entfernt, CamelCase in snake_case umgewandelt. Unbekannte IDs erscheinen
// als raw/id_<nummer>.
var observationNames = map[int]string{
	1:   "self_test_result",
	2:   "self_test_details",
	5:   "debug_log",
	10:  "wifi_event",
	11:  "charger_offline_reason",
	13:  "easee_link_command_response",
	14:  "easee_link_data_received",
	15:  "local_pre_authorize_enabled",
	16:  "local_authorize_offline_enabled",
	17:  "allow_offline_tx_for_unknown_id",
	18:  "erratic_ev_max_toggles",
	19:  "backplate_type",
	20:  "site_structure",
	21:  "detected_power_grid_type",
	22:  "circuit_max_current_p1",
	23:  "circuit_max_current_p2",
	24:  "circuit_max_current_p3",
	25:  "location",
	26:  "site_id_string",
	27:  "site_id_numeric",
	28:  "rfid_auth_timeout_sec",
	30:  "lock_cable_permanently",
	31:  "is_enabled",
	32:  "temperature_monitor_state",
	33:  "circuit_sequence_number",
	34:  "single_phase_number",
	35:  "enable3_phases_deprecated",
	36:  "wi_fi_ssid",
	37:  "enable_idle_current",
	38:  "phase_mode",
	39:  "forced_three_phase_on_it_with_gnd_fault",
	40:  "led_strip_brightness",
	41:  "local_authorization_required",
	42:  "authorization_required",
	43:  "remote_start_required",
	44:  "smart_button_enabled",
	45:  "offline_charging_mode",
	46:  "led_mode",
	47:  "max_charger_current",
	48:  "dynamic_charger_current",
	50:  "offline_max_circuit_current_p1",
	51:  "offline_max_circuit_current_p2",
	52:  "offline_max_circuit_current_p3",
	54:  "release_cable_at_power_off",
	56:  "listen_to_control_pulse",
	57:  "control_pulse_rtt",
	62:  "schedule_charging_schedule",
	65:  "paired_equalizer",
	68:  "wi_fi_ap_enabled",
	69:  "paired_user_id_token",
	70:  "circuit_total_allocated_phase_conductor_current_l1",
	71:  "circuit_total_allocated_phase_conductor_current_l2",
	72:  "circuit_total_allocated_phase_conductor_current_l3",
	73:  "circuit_total_phase_conductor_current_l1",
	74:  "circuit_total_phase_conductor_current_l2",
	75:  "circuit_total_phase_conductor_current_l3",
	76:  "number_of_cars_connected",
	77:  "number_of_cars_charging",
	78:  "number_of_cars_in_queue",
	79:  "number_of_cars_fully_charged",
	80:  "charger_firmware",
	81:  "iccid",
	82:  "modem_fw_id",
	83:  "ota_error_code",
	84:  "mobile_network_operator",
	89:  "reboot_reason",
	90:  "power_pcb_version",
	91:  "com_pcb_version",
	96:  "reason_for_no_current",
	97:  "load_balancing_number_of_connected_chargers",
	98:  "udp_num_of_connected_nodes",
	99:  "local_connection",
	100: "pilot_mode",
	101: "car_connected_deprecated",
	102: "smart_charging",
	103: "cable_locked",
	104: "cable_rating",
	105: "pilot_high",
	106: "pilot_low",
	107: "back_plate_id",
	108: "user_id_token_reversed",
	109: "charger_op_mode",
	110: "output_phase",
	111: "dynamic_circuit_current_p1",
	112: "dynamic_circuit_current_p2",
	113: "dynamic_circuit_current_p3",
	114: "output_current",
	115: "derated_current",
	116: "derating_active",
	117: "debug_string",
	118: "error_string",
	119: "error_code",
	120: "total_power",
	121: "session_energy",
	122: "energy_per_hour",
	123: "legacy_ev_status",
	124: "lifetime_energy",
	125: "lifetime_relay_switches",
	126: "lifetime_hours",
	127: "dynamic_current_offline_fallback_depricated",
	128: "user_id_token",
	129: "charging_session",
	130: "cell_rssi",
	131: "cell_rat",
	132: "wi_fi_rssi",
	133: "cell_address",
	134: "wi_fi_address",
	135: "wi_fi_type",
	136: "local_rssi",
	137: "master_back_plate_id",
	138: "local_tx_power",
	139: "local_state",
	140: "found_wi_fi",
	141: "charger_rat",
	142: "cellular_interface_error_count",
	143: "cellular_interface_reset_count",
	144: "wifi_interface_error_count",
	145: "wifi_interface_reset_count",
	146: "local_node_type",
	147: "local_radio_channel",
	148: "local_short_address",
	149: "local_parent_addr_or_num_of_nodes",
	150: "temp_max",
	151: "temp_ambient_power_board",
	152: "temp_input_t2",
	153: "temp_input_t3",
	154: "temp_input_t4",
	155: "temp_input_t5",
	160: "temp_output_n",
	161: "temp_output_l1",
	162: "temp_output_l2",
	163: "temp_output_l3",
	164: "temp_relay_n",
	165: "temp_relay_l",
	166: "temp_ambient_power_board_top",
	170: "temp_ambient",
	171: "light_ambient",
	172: "int_rel_humidity",
	173: "back_plate_locked",
	174: "current_motor",
	175: "back_plate_hall_sensor",
	182: "in_current_t2",
	183: "in_current_t3",
	184: "in_current_t4",
	185: "in_current_t5",
	190: "in_voltage_t1_t2",
	191: "in_voltage_t1_t3",
	192: "in_voltage_t1_t4",
	193: "in_voltage_t1_t5",
	194: "in_voltage_t2_t3",
	195: "in_voltage_t2_t4",
	196: "in_voltage_t2_t5",
	197: "in_voltage_t3_t4",
	198: "in_voltage_t3_t5",
	199: "in_voltage_t4_t5",
	200: "nominal_voltage",
	202: "out_volt_pin1to2",
	203: "out_volt_pin1to3",
	204: "out_volt_pin1to4",
	205: "out_volt_pin1to5",
	206: "out_volt_pin2to3",
	210: "volt_level33",
	211: "volt_level5",
	212: "volt_level12",
	219: "fatal_error_code",
	220: "ltersrp",
	221: "ltesinr",
	222: "ltersrq",
	223: "charging_session_start",
	230: "eq_available_current_p1",
	231: "eq_available_current_p2",
	232: "eq_available_current_p3",
	240: "diagnostics_string",
	241: "wi_fi_mac_address",
	250: "connected_to_cloud",
	251: "cloud_disconnect_reason",
}

// sensitiveObservations werden auch bei eingeschalteten Rohwerten nie
// publiziert und nicht in live.json geschrieben: WLAN-Name, RFID-/Ausweis-
// Token, SIM-ICCID, MAC-Adressen, Standort mit Name und Telefon (20), IP (134),
// sichtbare WLANs (140) und Ladevorgaenge mit Ausweis-Token (129, 223).
var sensitiveObservations = map[int]bool{20: true, 36: true, 69: true, 81: true, 108: true, 128: true, 129: true, 134: true, 140: true, 223: true, 241: true}

// Observation-IDs, die der Dienst selbst auswertet.
const (
	obsCircuitMaxP1    = 22
	obsPhaseMode       = 38
	obsMaxCurrent      = 47
	obsDynamicCurrent  = 48
	obsReasonNoCurrent = 96
	obsOpMode          = 109
	obsOutputPhase     = 110
	obsDynCircuitP1    = 111
	obsDynCircuitP2    = 112
	obsDynCircuitP3    = 113
	obsOutputCurrent   = 114
	obsTotalPowerKW    = 120
	obsSessionKWh      = 121
	obsLifetimeKWh     = 124
	obsCurrentT3       = 183
	obsCurrentT4       = 184
	obsCurrentT5       = 185
	obsConnectedCloud  = 250
)

// opModeText: Easee chargerOpMode (Tabelle wie in pyeasee/charger.py STATUS).
var opModeText = map[int]string{
	0: "offline",
	1: "kein Fahrzeug",
	2: "wartet auf Start",
	3: "lädt",
	4: "fertig",
	5: "Fehler",
	6: "bereit",
	7: "wartet auf Freigabe",
	8: "Abmeldung",
}

// carConnected: in diesen Betriebszustaenden steckt ein Auto.
func carConnected(opMode int) bool {
	switch opMode {
	case 2, 3, 4, 6, 7:
		return true
	}
	return false
}
