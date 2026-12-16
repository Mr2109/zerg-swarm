#!/bin/bash
# inspection-fill-cron.sh —— cron 入口（无参）：静默，只在真派了/失败时输出
exec bash "$HOME/.hermes/scripts/inspection-fill.sh"
