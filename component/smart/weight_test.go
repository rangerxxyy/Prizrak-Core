package smart

import (
	"math"
	"testing"
)

func TestIdentifyConnectionSceneZeroSafe(t *testing.T) {
	cases := []struct {
		name            string
		isUDP           bool
		latency         int64
		uploadMB        float64
		downloadMB      float64
		maxUploadRate   float64
		maxDownloadRate float64
		durationMin     float64
		want            sceneKind
	}{
		{
			name:        "zero duration falls back to web without div-by-zero",
			uploadMB:    10,
			downloadMB:  50,
			durationMin: 0,
			want:        sceneWeb,
		},
		{
			name:        "negative duration falls back to web",
			uploadMB:    1,
			downloadMB:  1,
			durationMin: -1,
			want:        sceneWeb,
		},
		{
			name:            "streaming with zero upload stays valid",
			downloadMB:      30,
			uploadMB:        0,
			maxDownloadRate: 2500,
			maxUploadRate:   0,
			durationMin:     2,
			want:            sceneStreaming,
		},
		{
			name:            "transfer with high download",
			downloadMB:      150,
			uploadMB:        0,
			maxDownloadRate: 8000,
			durationMin:     2,
			want:            sceneTransfer,
		},
		{
			name:            "interactive UDP",
			isUDP:           true,
			latency:         60,
			uploadMB:        1,
			downloadMB:      2,
			maxUploadRate:   300,
			maxDownloadRate: 400,
			durationMin:     5,
			want:            sceneInteractive,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := identifyConnectionScene(tc.isUDP, tc.latency, tc.uploadMB, tc.downloadMB, tc.maxUploadRate, tc.maxDownloadRate, tc.durationMin)
			if got != tc.want {
				t.Fatalf("identifyConnectionScene() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCalculateTrafficFactorNeverNegativeOrNaN(t *testing.T) {
	tinyValues := []float64{0, 1e-9, 1e-6, 1e-5, 0.0001, 0.001, 0.004, 1, 100}
	for _, mb := range tinyValues {
		f := calculateTrafficFactor(mb, 50, 0.5, 100, 10, 1.0, true)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			t.Fatalf("calculateTrafficFactor(%v) returned non-finite %v", mb, f)
		}
		if f < 0 {
			t.Fatalf("calculateTrafficFactor(%v) = %v, want >= 0", mb, f)
		}
		if f > 1.25 {
			t.Fatalf("calculateTrafficFactor(%v) = %v, want <= 1.25", mb, f)
		}
	}
}

func TestCalculateWeightZeroDurationAndTinyTraffic(t *testing.T) {
	w, _ := CalculateWeight(&ModelInput{
		Success:            5,
		Failure:            0,
		ConnectTime:        40,
		Latency:            60,
		UploadTotal:        1e-6,
		DownloadTotal:      1e-6,
		ConnectionDuration: 0,
		IsTCP:              true,
	}, 1.0)
	if math.IsNaN(w) || math.IsInf(w, 0) || w <= 0 {
		t.Fatalf("CalculateWeight() = %v, want finite > 0", w)
	}
}
