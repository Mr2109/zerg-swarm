#!/bin/bash
# idea-collect-cron.sh —— 回收环 cron 入口：没有新回收就静默（watchdog 模式）
exec bash "$HOME/.hermes/scripts/idea-collect.sh"
