package lightgbm

import (
	"encoding/binary"
	"github.com/metacubex/mihomo/component/smart"
	"io"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestDenseBounds(t *testing.T) {
	for _, c := range []struct {
		i, r, b, n, l int
		ok            bool
	}{{32767, 0, 0, 32768, 0, true}, {1, 32767, 0, 2, 0, false}, {-1, 0, 32767, 0, 1, true}, {-2, 0, 32767, 0, 2, false}, {-3, 0, 0, 0, 2, false}, {9, 0, 0, 9, 0, false}, {math.MinInt, 0, 0, 3, 3, false}, {math.MaxInt, 0, 0, 3, 3, false}} {
		if _, ok := denseIndex(c.i, c.r, c.b, c.n, c.l); ok != c.ok {
			t.Fatal(c)
		}
	}
}
func TestDenseIntegration(t *testing.T) {
	dir := os.Getenv("SMART_FIXTURES")
	if dir == "" {
		t.Skip("set SMART_FIXTURES to frozen finalists")
	}
	for _, name := range []string{"local", "clock"} {
		path := filepath.Join(dir, name+".bin")
		var d, l WeightModel
		t.Setenv("PRIZRAK_SMART_BACKEND", "leaves")
		if err := l.loadModel(path); err != nil || l.model == nil {
			t.Fatal(err)
		}
		t.Setenv("PRIZRAK_SMART_BACKEND", "")
		if err := d.loadModel(path); err != nil || d.dense == nil {
			t.Fatal(err)
		}
		check := func(x []float64) {
			a := d.dense.predict(d.transforms, append([]float64(nil), x...))
			b := l.model.PredictSingle(l.transforms.ApplyTransforms(x), 0)
			if math.Float64bits(a) != math.Float64bits(b) {
				t.Fatalf("%v vs %v %v", a, b, x)
			}
		}
		for i := 0; i < MaxFeatureSize; i++ {
			for _, v := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), math.MaxFloat64, -math.MaxFloat64, -1, math.SmallestNonzeroFloat64, math.Copysign(0, -1)} {
				x := make([]float64, MaxFeatureSize)
				x[i] = v
				check(x)
			}
		}
		if os.Getenv("SMART_LONG") != "" {
			rng := rand.New(rand.NewSource(781))
			for i := 0; i < 125000; i++ {
				var x [MaxFeatureSize]float64
				for j := range x {
					x[j] = rng.NormFloat64() * 8
				}
				check(x[:])
			}
			f, err := os.Open(filepath.Join(os.Getenv("SMART_LONG"), name+".dat"))
			if err != nil {
				t.Fatal(err)
			}
			var header [2]uint32
			if err = binary.Read(f, binary.LittleEndian, &header); err != nil || header[1] != 30 || header[0] < 110000 || header[0] > 1000000 {
				t.Fatal(header, err)
			}
			raw, err := io.ReadAll(f)
			f.Close()
			if err != nil {
				t.Fatal(err)
			}
			n := int(header[0])
			if len(raw) != n*31*8 {
				t.Fatal("truncated vectors")
			}
			for i := 0; i < n; i++ {
				var x [32]float64
				for j := 0; j < 30; j++ {
					x[j] = math.Float64frombits(binary.LittleEndian.Uint64(raw[(30*i+j)*8:]))
				}
				got := d.dense.predict(d.transforms, x[:])
				if math.Float64bits(got) != binary.LittleEndian.Uint64(raw[(n*30+i)*8:]) {
					t.Fatal(i)
				}
			}
		}
		input := &smart.ModelInput{Success: 1, IsTCP: true, DownloadTotal: 1, ConnectionDuration: .005}
		if _, ok := d.PredictWeight(input, 1); ok {
			t.Fatal("cold guard")
		}
		input.Success = 2
		want, ok := l.PredictWeight(input, 1)
		if !ok {
			t.Fatal("reference")
		}
		if n := testing.AllocsPerRun(200, func() { d.PredictWeight(input, 1) }); n != 0 {
			t.Fatal("allocations", n)
		}
		var wg sync.WaitGroup
		for i := 0; i < 8; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for j := 0; j < 1000; j++ {
					if got, ok := d.PredictWeight(input, 1); !ok || got != want {
						t.Error(got, want)
						return
					}
				}
			}()
		}
		for i := 0; i < 6; i++ {
			if err := d.loadModel(path); err != nil {
				t.Fatal(err)
			}
		}
		wg.Wait()
		if err := d.loadModel(path + ".missing"); err == nil || d.dense == nil {
			t.Fatal("bad reload")
		}
		if err := d.loadModel(filepath.Join(dir, "volume.bin")); err != nil || d.model == nil || d.dense != nil {
			t.Fatal("fallback", err)
		}
	}
}
func TestDenseFullInputs(t *testing.T) {
	dir := os.Getenv("SMART_FIXTURES")
	if dir == "" {
		t.Skip("set SMART_FIXTURES")
	}
	hosts := []string{"", "localhost", "probe.test", "DNS.example", "[::1]", "127.0.0.1", "video.example", "API.test", "example.com"}
	for _, name := range []string{"local", "clock"} {
		path := filepath.Join(dir, name+".bin")
		var d, l WeightModel
		t.Setenv("PRIZRAK_SMART_BACKEND", "leaves")
		if err := l.loadModel(path); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PRIZRAK_SMART_BACKEND", "")
		if err := d.loadModel(path); err != nil || d.dense == nil || d.dense.compiled != hasCompiledDense {
			t.Fatal(err)
		}
		rng := rand.New(rand.NewSource(145))
		for i := 0; i < 10000; i++ {
			in := &smart.ModelInput{Success: int64(i % 100), Failure: int64(i % 7), ConnectTime: int64(i % 350), Latency: int64(i % 270), Host: hosts[i%len(hosts)], DestPort: uint16(i % 65536), DestIP: "192.0.2.1", IsUDP: i%2 == 0, IsTCP: i%2 != 0, DownloadTotal: rng.Float64() * 7, UploadTotal: rng.Float64(), ConnectionDuration: rng.Float64(), MaxdownloadRate: rng.Float64() * 20480, LossRate: rng.Float64() * .08, CumulLossRate: rng.Float64() * .06}
			a, ok := d.PredictWeight(in, 1.3)
			b, valid := l.PredictWeight(in, 1.3)
			if a != b || ok != valid || (a < .4) != (b < .4) {
				t.Fatal(i, a, b)
			}
		}
	}
}
func TestDenseCategories(t *testing.T) {
	prepareDenseKeywords()
	d := new(denseForest)
	for i, k := range allDomainKeywords {
		for _, host := range []string{"www." + k.keyword + ".test", k.keyword + allDomainKeywords[len(allDomainKeywords)-1-i].keyword, "192.0.2.1", "example.net", "[::1]", "UPPER.Example"} {
			a, b := d.address(host, ""), extractDomainTypeFeature(host)
			for _, port := range []uint16{53, 443, 80, 9000, 65535} {
				p := extractPortFeature(port)
				if deriveConnectionType(port, a, p) != deriveConnectionType(port, b, p) {
					t.Fatal(host, port, a, b)
				}
			}
		}
	}
}
