#!/bin/bash
# receive-scan-cron.sh —— 收件扫描（M-6）：只在三档有变化时输出（watchdog）
exec bash "$HOME/.hermes/scripts/receive.sh" scan
