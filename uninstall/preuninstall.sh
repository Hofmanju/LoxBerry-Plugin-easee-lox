#!/bin/bash
systemctl stop easeelox.service 2>/dev/null
systemctl disable easeelox.service 2>/dev/null
rm -f /etc/systemd/system/easeelox.service
rm -f /etc/logrotate.d/easeelox
systemctl daemon-reload
exit 0
