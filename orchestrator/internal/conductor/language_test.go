package conductor

import "testing"

func TestLikelyTurkish(t *testing.T) {
	tests := []struct {
		input string
		want  bool
	}{
		{"scan the server for open ports", false},
		{"have you checked the logs?", false},
		{"give me the report", false},
		{"verify event logs on 10.0.0.5", false},
		{"check reverse proxy behavior", false},
		{"Lütfen hedefi tara", true},
		{"lutfen bu hedefi tara", true},
		{"rapor ve sonuc nedir", true},
		{"merhaba, zafiyet kontrol yap", true},
		{"sunucuda açık port var mı", true},
	}
	for _, tt := range tests {
		if got := LikelyTurkish(tt.input); got != tt.want {
			t.Errorf("LikelyTurkish(%q) = %v, want %v", tt.input, got, tt.want)
		}
	}
}
