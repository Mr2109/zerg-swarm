package blob

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// ─────────────────────── 3a · 跨茧清单总线（bus）───────────────────────
//
// 设计口径（与任务单 3a 逐条对应）：
//
//	· **只传 sha，不传字节**：一条记录里最大的是 `sha`（64 hex）＋元数据；正文在 CAS，
//	  接收方按 sha 自己去 CAS 取（同卷硬链 ⇒ 零拷贝）。
//	· **单条 ≤ 4 KiB**：帧头 + 载荷一起卡；超了拒发（不是截断 —— 截断的清单等于假清单）。
//	· **O_APPEND 单次写**：一条记录 = 一次 `write(2)`。崩溃时最坏是尾部半条，
//	  **不会**把前一条撕开（APFS 上 4 KiB 单写实测见 `manifest_test.go` 的 kill 注入）。
//	· **单调 seq**：seq 由写锁内「上一条有效记录 +1」算出，不依赖墙钟；读取按 seq 排，
//	  墙钟只做展示。跨机时钟回拨不会让顺序翻转。
//	· **尾部半条可修**：下一个写者持锁时先扫到最后一个**完整**帧，把残尾 truncate 掉
//	  再追加 —— 否则残尾后面再追加，读者永远读不过去（这是「半成品」故障的必修面）。
const (
	busMagic    = "ZBUS1\n"
	busMaxBody  = 4096 // 单条清单载荷上限（任务单 3a 的 4 KiB）
	busHdrLen   = len(busMagic) + 8 + 2 + 4
	busMaxFrame = busHdrLen + busMaxBody
)

var (
	ErrBusTooLarge = fmt.Errorf("blob: 清单单条超过 %d 字节 ⇒ 拒发", busMaxBody)
	nameRe         = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)
)

// BusRecord —— 一条跨茧清单。字段刻意少：清单是**索引**，不是文档。
type BusRecord struct {
	Seq   uint64            `json:"seq"`
	TS    int64             `json:"ts"` // unix 纳秒（展示用；排序看 Seq）
	NS    string            `json:"ns"`
	Topic string            `json:"topic"`
	SHA   string            `json:"sha"`
	Bytes int64             `json:"bytes,omitempty"`
	Meta  map[string]string `json:"meta,omitempty"`
}

// Bus —— 总线根（`<Store.Root>/bus`）。
type Bus struct {
	Root string
	Now  func() time.Time
}

// OpenBus —— 绑定到 CAS 根的 bus 子目录。
func OpenBus(root string) (*Bus, error) {
	if strings.TrimSpace(root) == "" {
		return nil, fmt.Errorf("blob: bus 根不能为空")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	return &Bus{Root: filepath.Join(abs, "bus"), Now: time.Now}, nil
}

func (b *Bus) now() time.Time {
	if b.Now != nil {
		return b.Now()
	}
	return time.Now()
}

func (b *Bus) logPath(ns, topic string) (string, error) {
	if !nameRe.MatchString(ns) {
		return "", fmt.Errorf("blob: 命名空间非法 %q（要 ^[a-z0-9][a-z0-9_-]{0,62}$）", ns)
	}
	if !nameRe.MatchString(topic) {
		return "", fmt.Errorf("blob: 主题非法 %q（要 ^[a-z0-9][a-z0-9_-]{0,62}$）", topic)
	}
	dir := filepath.Join(b.Root, ns)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return filepath.Join(dir, topic+".log"), nil
}

// Publish —— 追加一条；返回分配到的 seq。
//
// ★ 发布与引用是一条链：用 `PublishRef` 才保证「清单指向的件」在 GC 眼里有引用；
// 裸 `Publish` 只写清单（调用方自担「别让 GC 把它收走」）。
func (b *Bus) Publish(ns, topic string, rec BusRecord) (uint64, error) {
	if !shaRe.MatchString(rec.SHA) {
		return 0, ErrBadSHA
	}
	p, err := b.logPath(ns, topic)
	if err != nil {
		return 0, err
	}
	lk, err := os.OpenFile(p+".lock", os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return 0, err
	}
	defer lk.Close()
	if err := flockEx(lk); err != nil {
		return 0, err
	}
	defer funlock(lk)

	// O_APPEND 是口径的一部分：追加语义由内核保证，不靠「先 Seek 再 Write」。
	f, err := os.OpenFile(p, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o644)
	if err != nil {
		return 0, err
	}
	defer f.Close()

	lastSeq, validEnd, err := scanLog(f)
	if err != nil {
		return 0, err
	}
	if err := repairTail(f, p, validEnd); err != nil {
		return 0, err
	}

	rec.Seq = lastSeq + 1
	rec.NS, rec.Topic = ns, topic
	if rec.TS == 0 {
		rec.TS = b.now().UnixNano()
	}
	body, err := json.Marshal(rec)
	if err != nil {
		return 0, err
	}
	if len(body) > busMaxBody {
		return 0, fmt.Errorf("%w（本条 %d 字节；省掉 meta 或拆条）", ErrBusTooLarge, len(body))
	}
	frame := make([]byte, busHdrLen+len(body))
	copy(frame, busMagic)
	binary.BigEndian.PutUint64(frame[6:], rec.Seq)
	binary.BigEndian.PutUint16(frame[14:], uint16(len(body)))
	binary.BigEndian.PutUint32(frame[16:], crc32.ChecksumIEEE(body))
	copy(frame[busHdrLen:], body)

	// ★ 一次 write：4 KiB 以内单写，kill -9 只会丢整条或留残尾，不会撕开前一条。
	if _, err := f.Write(frame); err != nil {
		return 0, err
	}
	if err := f.Sync(); err != nil {
		return 0, err
	}
	if err := fsyncDir(filepath.Dir(p)); err != nil {
		return 0, err
	}
	return rec.Seq, nil
}

// repairTail —— 把最后一个完整帧之后的残尾截掉（持锁调用）。
func repairTail(f *os.File, path string, validEnd int64) error {
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	if fi.Size() <= validEnd {
		return nil
	}
	if err := f.Truncate(validEnd); err != nil {
		return fmt.Errorf("blob: 修总线残尾失败（%s）：%w", path, err)
	}
	return f.Sync()
}

// scanLog —— 从 0 扫到最后一个完整帧；返回 (lastSeq, validEnd)。
func scanLog(f *os.File) (uint64, int64, error) {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return 0, 0, err
	}
	r := bufio.NewReaderSize(f, 64*1024)
	var off int64
	var last uint64
	hdr := make([]byte, busHdrLen)
	for {
		if _, err := io.ReadFull(r, hdr); err != nil {
			if err == io.EOF || err == io.ErrUnexpectedEOF {
				return last, off, nil
			}
			return 0, off, err
		}
		if string(hdr[:6]) != busMagic {
			return last, off, nil
		}
		blen := int(binary.BigEndian.Uint16(hdr[14:16]))
		if blen <= 0 || blen > busMaxBody {
			return last, off, nil
		}
		body := make([]byte, blen)
		if _, err := io.ReadFull(r, body); err != nil {
			return last, off, nil
		}
		if crc32.ChecksumIEEE(body) != binary.BigEndian.Uint32(hdr[16:20]) {
			return last, off, nil
		}
		var rec BusRecord
		if err := json.Unmarshal(body, &rec); err != nil {
			return last, off, nil
		}
		if rec.Seq <= last {
			return last, off, nil // seq 不增 ⇒ 视为尾部坏数据，后面的不认
		}
		last = rec.Seq
		off += int64(busHdrLen + blen)
	}
}

// PublishRef —— 「记账 + 发布」的唯一正门：先 Ref（GC 立刻看得见），再追加清单。
//
// ★ 顺序不能反：先清单后引用，两步之间崩溃就会留下「清单指向一件无引用的 blob」，
// 而 GC 恰好可以把它收走 ⇒ 清单里出现悬空 sha。
func (b *Bus) PublishRef(s *Store, ns, topic string, rec BusRecord) (uint64, error) {
	if err := s.Ref(rec.SHA, ns, "bus:"+topic); err != nil {
		return 0, err
	}
	return b.Publish(ns, topic, rec)
}

// ReadStats —— 一次读的读数：Torn 说明尾部有半条（读取方应只信 Records）。
type ReadStats struct {
	Records    int    `json:"records"`
	LastSeq    uint64 `json:"last_seq"`
	Torn       bool   `json:"torn"`
	ValidBytes int64  `json:"valid_bytes"`
	SizeBytes  int64  `json:"size_bytes"`
}

// Read —— 读出全部**完整**记录（按 seq 升序；残尾只报不修 —— 修是写者的事）。
func (b *Bus) Read(ns, topic string) ([]BusRecord, ReadStats, error) {
	p, err := b.logPath(ns, topic)
	if err != nil {
		return nil, ReadStats{}, err
	}
	f, err := os.Open(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ReadStats{}, nil
		}
		return nil, ReadStats{}, err
	}
	defer f.Close()
	fi, _ := f.Stat()
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, ReadStats{}, err
	}
	r := bufio.NewReaderSize(f, 64*1024)
	hdr := make([]byte, busHdrLen)
	var out []BusRecord
	var off int64
	for {
		if _, err := io.ReadFull(r, hdr); err != nil {
			break
		}
		if string(hdr[:6]) != busMagic {
			break
		}
		blen := int(binary.BigEndian.Uint16(hdr[14:16]))
		if blen <= 0 || blen > busMaxBody {
			break
		}
		body := make([]byte, blen)
		if _, err := io.ReadFull(r, body); err != nil {
			break
		}
		if crc32.ChecksumIEEE(body) != binary.BigEndian.Uint32(hdr[16:20]) {
			break
		}
		var rec BusRecord
		if err := json.Unmarshal(body, &rec); err != nil {
			break
		}
		if len(out) > 0 && rec.Seq <= out[len(out)-1].Seq {
			break // seq 不增 ⇒ 尾部坏数据，后面的不认（与 scanLog 同口径）
		}
		out = append(out, rec)
		off += int64(busHdrLen + blen)
	}
	st := ReadStats{Records: len(out), ValidBytes: off}
	if fi != nil {
		st.SizeBytes = fi.Size()
		st.Torn = fi.Size() > off
	}
	if len(out) > 0 {
		st.LastSeq = out[len(out)-1].Seq
	}
	return out, st, nil
}
