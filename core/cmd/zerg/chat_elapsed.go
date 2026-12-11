package main

import (
	"fmt"
	"time"
)

// elapsedBanner 返回一行「【耗时】<秒>s · 轮次 <n>」。
// d 用 d.Seconds() 取整（向零截断）后以秒计。
func elapsedBanner(d time.Duration, rounds int) string {
	return fmt.Sprintf("【耗时】%ds · 轮次 %d", int(d.Seconds()), rounds)
}
