package gateway

import (
	"testing"
	"time"
)

func TestGatewayTokensPerSec(t *testing.T) {
	g := &Gateway{rateWin: &RateWindow{}}
	if got := g.TokensPerSec("Mr2109"); got != 0 {
		t.Fatalf("无样本应给 0，得到 %v", got)
	}
	g.rateWin.Add("Mr2109", 600, time.Second)
	if got := g.TokensPerSec("Mr2109"); got < 500 || got > 700 {
		t.Fatalf("近 60s 均值应≈600，得到 %v", got)
	}
	if got := g.TokensPerSec("pc02"); got != 0 {
		t.Fatalf("别的机应 0，得到 %v", got)
	}
	var nilG *Gateway
	if got := nilG.TokensPerSec("Mr2109"); got != 0 {
		t.Fatalf("nil 网关应 0，得到 %v", got)
	}
}
