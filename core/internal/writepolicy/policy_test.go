package writepolicy

import "testing"

func TestJudge(t *testing.T) {
	tests := []struct {
		name          string
		req           Request
		wantAllow     bool
		wantNeedHuman bool
	}{
		{
			name:          "main+memory 拒",
			req:           Request{Actor: ActorMain, Kind: WMemory},
			wantAllow:     false,
			wantNeedHuman: false,
		},
		{
			name:          "main+skill 拒",
			req:           Request{Actor: ActorMain, Kind: WSkill},
			wantAllow:     false,
			wantNeedHuman: false,
		},
		{
			name:          "main+code 拒",
			req:           Request{Actor: ActorMain, Kind: WCode},
			wantAllow:     false,
			wantNeedHuman: false,
		},
		{
			name:          "main+ticket 允许",
			req:           Request{Actor: ActorMain, Kind: WTicket},
			wantAllow:     true,
			wantNeedHuman: false,
		},
		{
			name:          "sub+memory(非批量) 允许且 !NeedHuman",
			req:           Request{Actor: ActorSub, Kind: WMemory},
			wantAllow:     true,
			wantNeedHuman: false,
		},
		{
			name:          "sub+memory(批量) 允许且 NeedHuman",
			req:           Request{Actor: ActorSub, Kind: WMemory, Batch: true},
			wantAllow:     true,
			wantNeedHuman: true,
		},
		{
			name:          "sub+memory(ChangesDecided=true) NeedHuman",
			req:           Request{Actor: ActorSub, Kind: WMemory, ChangesDecided: true},
			wantAllow:     true,
			wantNeedHuman: true,
		},
		{
			name:          "sub+code 允许",
			req:           Request{Actor: ActorSub, Kind: WCode},
			wantAllow:     true,
			wantNeedHuman: false,
		},
		{
			name:          "human+memory 允许且 !NeedHuman",
			req:           Request{Actor: ActorHuman, Kind: WMemory},
			wantAllow:     true,
			wantNeedHuman: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Judge(tt.req)
			if got.Allow != tt.wantAllow {
				t.Errorf("Allow = %v, want %v (why=%q)", got.Allow, tt.wantAllow, got.Why)
			}
			if got.NeedHuman != tt.wantNeedHuman {
				t.Errorf("NeedHuman = %v, want %v (why=%q)", got.NeedHuman, tt.wantNeedHuman, got.Why)
			}
		})
	}
}
