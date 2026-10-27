package blob

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func newBus(t *testing.T) (*Bus, *Store) {
	t.Helper()
	s := newStore(t)
	b, err := OpenBus(s.Root)
	if err != nil {
		t.Fatal(err)
	}
	return b, s
}

// 正控：并发发 200 条 ⇒ seq 恰为 1..200，无重号；读者按 seq 升序。
func TestPublishSeqMonotonicConcurrent(t *testing.T) {
	b, s := newBus(t)
	const G, N = 20, 10
	var wg sync.WaitGroup
	errs := make(chan error, G*N)
	for g := 0; g < G; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < N; i++ {
				r, err := s.PutBytes([]byte(strings.Repeat("x", 32+g*N+i)))
				if err != nil {
					errs <- err
					return
				}
				if _, err := b.Publish("app", "feed", BusRecord{SHA: r.SHA, Bytes: r.Bytes}); err != nil {
					errs <- err
				}
			}
		}(g)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	recs, st, err := b.Read("app", "feed")
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != G*N || st.Torn {
		t.Fatalf("记录 %d 条（要 %d）torn=%v", len(recs), G*N, st.Torn)
	}
	for i, r := range recs {
		if r.Seq != uint64(i+1) {
			t.Fatalf("第 %d 条 seq=%d（要 %d）", i, r.Seq, i+1)
		}
		if r.SHA == "" {
			t.Fatal("清单条必须带 sha（只传引用不传字节）")
		}
	}
}

// 边界：4 KiB 是**载荷**上限；4097 拒、4096 收。
func TestRecord4KiBBoundary(t *testing.T) {
	b, s := newBus(t)
	r, _ := s.PutBytes([]byte("payload"))
	// 夹具必须按**发布后**的字段（seq/ns/topic 都由 Publish 填）对准 4096：
	// 只按入参算会少算 seq/ns/topic 三个键，边界就成了假的。
	pad := func(n int) map[string]string { return map[string]string{"p": strings.Repeat("x", n)} }
	mk := func(total int) BusRecord {
		lo, hi := 0, total
		for lo < hi {
			mid := (lo + hi + 1) / 2
			rec := BusRecord{Seq: 1, NS: "app", Topic: "edge", SHA: r.SHA, TS: 1, Meta: pad(mid)}
			bb, _ := json.Marshal(rec)
			if len(bb) <= total {
				lo = mid
			} else {
				hi = mid - 1
			}
		}
		return BusRecord{SHA: r.SHA, TS: 1, Meta: pad(lo)}
	}
	ok := mk(busMaxBody)
	probe := ok
	probe.Seq, probe.NS, probe.Topic = 1, "app", "edge"
	bb, _ := json.Marshal(probe)
	if len(bb) != busMaxBody {
		t.Fatalf("夹具没对准：body=%d 要 %d", len(bb), busMaxBody)
	}
	if _, err := b.Publish("app", "edge", ok); err != nil {
		t.Fatalf("4096 应可发：%v", err)
	}
	tooBig := BusRecord{SHA: r.SHA, TS: 1, Meta: map[string]string{"p": strings.Repeat("y", busMaxBody)}}
	if _, err := b.Publish("app", "edge", tooBig); err == nil {
		t.Fatal("超 4 KiB 应拒发")
	}
}

// 故障（半成品）：残尾必须被读者识别、被下一个写者修掉，且 seq 不从残尾续。
func TestTornTailRepair(t *testing.T) {
	b, s := newBus(t)
	r, _ := s.PutBytes([]byte("x"))
	for i := 0; i < 3; i++ {
		if _, err := b.Publish("app", "t", BusRecord{SHA: r.SHA}); err != nil {
			t.Fatal(err)
		}
	}
	p := filepath.Join(b.Root, "app", "t.log")
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	// 半条帧：magic + 半个头（模拟 kill -9 落在 write 中间）。
	if _, err := f.Write([]byte(busMagic + "\x00\x00\x00")); err != nil {
		t.Fatal(err)
	}
	f.Close()

	recs, st, err := b.Read("app", "t")
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 3 || !st.Torn {
		t.Fatalf("残尾应只报 3 条且 torn=true：%d %+v", len(recs), st)
	}
	seq, err := b.Publish("app", "t", BusRecord{SHA: r.SHA})
	if err != nil {
		t.Fatal(err)
	}
	if seq != 4 {
		t.Fatalf("修尾后 seq=%d（要 4）", seq)
	}
	recs, st, _ = b.Read("app", "t")
	if len(recs) != 4 || st.Torn {
		t.Fatalf("修尾后应 4 条且无残尾：%d torn=%v", len(recs), st.Torn)
	}
	fi, _ := os.Stat(p)
	if fi.Size() != st.ValidBytes {
		t.Fatalf("残尾没被截掉：文件 %d 字节、有效 %d", fi.Size(), st.ValidBytes)
	}
	raw, _ := os.ReadFile(p)
	if len(raw) != int(st.ValidBytes) {
		t.Fatalf("文件长度 %d ≠ 有效长度 %d", len(raw), st.ValidBytes)
	}
}

// 负控：ns/topic 非法（路径穿越、大写、空）一律拒。
func TestBusNamesRejected(t *testing.T) {
	b, s := newBus(t)
	r, _ := s.PutBytes([]byte("x"))
	for _, ns := range []string{"", "../a", "A", "a/b", ".hidden"} {
		if _, err := b.Publish(ns, "t", BusRecord{SHA: r.SHA}); err == nil {
			t.Fatalf("ns %q 应拒", ns)
		}
	}
	if _, err := b.Publish("a", "../t", BusRecord{SHA: r.SHA}); err == nil {
		t.Fatal("topic 穿越应拒")
	}
}
