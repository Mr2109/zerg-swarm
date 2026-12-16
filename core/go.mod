module github.com/Mr2109/zerg-swarm/core

go 1.25.5

require github.com/go-chi/chi/v5 v5.2.1

// shared 是主控与子端共用的纯计算模块（资源裁决：《设计-资源管理器》§八）。
// 本地路径替换：仓库内两个模块（core / agent）用同一份实现，不发布、不联网取。
require github.com/Mr2109/zerg-swarm/shared v0.0.0

replace github.com/Mr2109/zerg-swarm/shared => ../shared

require (
	github.com/mark3labs/mcp-go v0.58.0
	github.com/tggo/goSentencePiece v1.1.0
	github.com/yalue/onnxruntime_go v1.32.0
	golang.org/x/sys v0.47.0
	golang.org/x/tools v0.47.0
	gopkg.in/natefinch/lumberjack.v2 v2.2.1
	gopkg.in/yaml.v3 v3.0.1
	modernc.org/sqlite v1.57.0
)

require (
	github.com/dustin/go-humanize v1.0.1 // indirect
	github.com/google/jsonschema-go v0.4.2 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/hanwen/go-fuse/v2 v2.12.1 // indirect
	github.com/mattn/go-isatty v0.0.24 // indirect
	github.com/ncruces/go-strftime v1.0.0 // indirect
	github.com/remyoudompheng/bigfft v0.0.0-20230129092748-24d4a6f8daec // indirect
	github.com/santhosh-tekuri/jsonschema/v6 v6.0.2 // indirect
	github.com/spf13/cast v1.7.1 // indirect
	github.com/uudashr/gocognit v1.3.0 // indirect
	github.com/yosida95/uritemplate/v3 v3.0.2 // indirect
	golang.org/x/mod v0.38.0 // indirect
	golang.org/x/sync v0.21.0 // indirect
	golang.org/x/text v0.14.0 // indirect
	google.golang.org/protobuf v1.36.11 // indirect
	modernc.org/libc v1.74.4 // indirect
	modernc.org/mathutil v1.7.1 // indirect
	modernc.org/memory v1.11.0 // indirect
)
