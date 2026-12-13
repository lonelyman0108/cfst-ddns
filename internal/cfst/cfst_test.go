package cfst

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/lonelyman0108/cfst-ddns/internal/store"
)

func TestAssetName(t *testing.T) {
	cases := map[[3]string]string{
		{"linux", "amd64", ""}:   "cfst_linux_amd64.tar.gz",
		{"linux", "arm", "7"}:    "cfst_linux_armv7.tar.gz",
		{"linux", "arm", "6"}:    "cfst_linux_armv6.tar.gz",
		{"linux", "mipsle", ""}:  "cfst_linux_mipsle.tar.gz",
		{"windows", "amd64", ""}: "cfst_windows_amd64.zip",
		{"darwin", "arm64", ""}:  "cfst_darwin_arm64.zip",
	}
	for in, want := range cases {
		got, err := AssetName(in[0], in[1], in[2])
		if err != nil || got != want {
			t.Errorf("%v: got %q %v, want %q", in, got, err, want)
		}
	}
	if _, err := AssetName("linux", "riscv64", ""); err == nil {
		t.Error("riscv64 应不支持")
	}
}

func TestMirrorURL(t *testing.T) {
	raw := "https://github.com/XIU2/CloudflareSpeedTest/releases/download/v2.3.5/cfst_linux_amd64.tar.gz"
	cases := map[string]string{
		"":                         raw,
		"https://mirror.example/":  "https://mirror.example/XIU2/CloudflareSpeedTest/releases/download/v2.3.5/cfst_linux_amd64.tar.gz",
		"https://gh.example/{url}": "https://gh.example/" + raw,
	}
	for mirror, want := range cases {
		if got := MirrorURL(mirror, raw); got != want {
			t.Errorf("MirrorURL(%q) = %q, want %q", mirror, got, want)
		}
	}
}

func TestSplitArgs(t *testing.T) {
	got, err := SplitArgs(`-url "https://a b/c" -cfcolo 'HKG,NRT'  -debug`)
	want := []string{"-url", "https://a b/c", "-cfcolo", "HKG,NRT", "-debug"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q %v", got, err)
	}
	if _, err := SplitArgs(`-url "abc`); err == nil {
		t.Fatal("未闭合引号应报错")
	}
}

func TestBuildArgs(t *testing.T) {
	c := store.SpeedTestConfig{Threads: 200, PingTimes: 4, DownloadCount: 5, DownloadTime: 10, Port: 443,
		Httping: true, HttpingCode: 200, CFColo: "hkg, nrt", MaxLatency: 250, MaxLossRate: 0.2, MinSpeed: 5,
		ExtraArgs: "-debug"}
	got, err := BuildArgs(c, "ip.txt", "out.csv")
	if err != nil {
		t.Fatal(err)
	}
	s := strings.Join(got, " ")
	want := "-debug -dn 5 -httping -httping-code 200 -cfcolo HKG,NRT -tl 250 -tlr 0.2 -sl 5 -f ip.txt -o out.csv -p 0"
	if s != want {
		t.Fatalf("got  %s\nwant %s", s, want)
	}
	// 默认值不输出，丢包率 1 不输出
	got, _ = BuildArgs(store.SpeedTestConfig{MaxLossRate: 1, MaxLatency: 9999}, "a", "b")
	if strings.Join(got, " ") != "-f a -o b -p 0" {
		t.Fatalf("got %v", got)
	}
	// 经代理测速强制 HTTPing
	got, _ = BuildArgs(store.SpeedTestConfig{MaxLossRate: 1, MaxLatency: 9999, NetworkMode: store.NetworkProxy}, "a", "b")
	if strings.Join(got, " ") != "-httping -f a -o b -p 0" {
		t.Fatalf("proxy mode got %v", got)
	}
}

func TestBuildArgsForIPs(t *testing.T) {
	c := store.SpeedTestConfig{Threads: 200, PingTimes: 4, Port: 443, MaxLatency: 9999, MaxLossRate: 1}
	got, err := BuildArgsForIPs(c, []string{" 1.1.1.1 ", "2606:4700::1", "1.1.1.1"}, "out.csv")
	if err != nil {
		t.Fatal(err)
	}
	want := "-ip 1.1.1.1,2606:4700::1 -o out.csv -p 0"
	if strings.Join(got, " ") != want {
		t.Fatalf("got %q, want %q", strings.Join(got, " "), want)
	}
	if strings.Contains(strings.Join(got, " "), "-f ") {
		t.Fatal("精确 IP 模式不应传入 -f")
	}

	c = store.SpeedTestConfig{Httping: true, HttpingCode: 200, URL: "https://example.com/url", MaxLatency: 9999, MaxLossRate: 1}
	got, err = BuildArgsForIPs(c, []string{"203.0.113.10"}, "out.csv")
	if err != nil {
		t.Fatal(err)
	}
	args := strings.Join(got, " ")
	for _, want := range []string{"-httping", "-httping-code 200", "-url https://example.com/url", "-ip 203.0.113.10", "-o out.csv", "-p 0"} {
		if !strings.Contains(args, want) {
			t.Fatalf("args %q missing %q", args, want)
		}
	}
}

func TestFilterHealthExtraArgs(t *testing.T) {
	raw := `-url "https://a b/c" -tp 8443 -cfcolo 'HKG,NRT' -httping -debug -allip -dd -f bad -tl 1 -sl 5 -dn 1 -ip 1.1.1.1 -o out.csv -p 0 -tll 10 -tlr 0.1 -v`
	probe := FilterHealthExtraArgs(raw, true)
	for _, want := range []string{`-url "https://a b/c"`, `-tp 8443`, `-cfcolo HKG,NRT`, `-httping`, `-debug`} {
		if !strings.Contains(probe, want) {
			t.Fatalf("probe=%q missing %q", probe, want)
		}
	}
	for _, drop := range []string{`-allip`, `-dd`, `-f`, `bad`, `-tl `, `-sl `, `-dn `, `-ip `, `-o `, `-p `, `-tll `, `-tlr `, `-v`} {
		if strings.Contains(probe, drop) {
			t.Fatalf("probe=%q should not contain %q", probe, drop)
		}
	}
	if _, err := BuildArgsForIPs(store.SpeedTestConfig{ExtraArgs: probe, MaxLossRate: 1}, []string{"1.1.1.1"}, "out.csv"); err != nil {
		t.Fatalf("filtered probe args rejected by BuildArgsForIPs: %v", err)
	}

	full := FilterHealthExtraArgs(raw, false)
	if !strings.Contains(full, `-allip`) {
		t.Fatalf("full=%q should retain -allip", full)
	}

	// 位置参数与 -- 之后的危险参数应截断
	if got := FilterHealthExtraArgs(`-tp 8443 positional -url https://x`, false); got != `-tp 8443` {
		t.Fatalf("positional truncation got %q", got)
	}
	if got := FilterHealthExtraArgs(`-tp 8443 -- -f bad`, false); got != `-tp 8443` {
		t.Fatalf("double-dash truncation got %q", got)
	}
	if got := FilterHealthExtraArgs(`-url "unclosed`, false); got != "" {
		t.Fatalf("invalid quotes got %q", got)
	}

	// 同时包含单引号、双引号和空格的参数应能无损往返 SplitArgs(quoteArg(s))
	mixed := `a 'b' "c"`
	quoted := quoteArg(mixed)
	parsed, err := SplitArgs(quoted)
	if err != nil {
		t.Fatalf("SplitArgs(quoteArg(%q)) unexpected error: %v (quoted=%q)", mixed, err, quoted)
	}
	if len(parsed) != 1 || parsed[0] != mixed {
		t.Fatalf("SplitArgs(quoteArg(%q)) = %#v, want [%q] (quoted=%q)", mixed, parsed, mixed, quoted)
	}
}

func TestExactIPsCanonicalAndSafeArguments(t *testing.T) {
	args, err := BuildArgsForIPs(store.SpeedTestConfig{MaxLossRate: 1}, []string{"2606:4700:0000:0000:0000:0000:0000:0001", "2606:4700::1", "::ffff:1.1.1.1", "1.1.1.1"}, "out")
	if err != nil || !strings.Contains(strings.Join(args, " "), "-ip 2606:4700::1,1.1.1.1 ") {
		t.Fatalf("args=%v err=%v", args, err)
	}
	for _, extra := range []string{"-ip 9.9.9.9", "-ip=9.9.9.9", "--f=bad", "-f bad", "-o bad", "-p 10", "positional", "-debug positional", "-- -f bad"} {
		if _, err := BuildArgsForIPs(store.SpeedTestConfig{ExtraArgs: extra}, []string{"1.1.1.1"}, "out"); err == nil {
			t.Errorf("unsafe extra args accepted: %q", extra)
		}
	}
}

func TestRunExactIPsEmptyNeverUsesDefaultFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fixture")
	}
	dir := t.TempDir()
	m := &Manager{Dir: dir}
	if err := os.WriteFile(m.BinPath(), []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(m.IPFile("v4"), []byte("1.0.0.0/8"), 0644)
	_, err := m.Run(context.Background(), RunOptions{IPType: "v4", IPs: []string{}, WorkDir: filepath.Join(dir, "work")}, &captured{})
	if err == nil || !strings.Contains(err.Error(), "精确 IP 列表为空") {
		t.Fatalf("empty exact list: %v", err)
	}
}

func TestRunExactIPsUsesNoRangeFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fixture")
	}
	dir := t.TempDir()
	m := &Manager{Dir: dir}
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > args.txt\nwhile [ \"$#\" -gt 0 ]; do\n if [ \"$1\" = -o ]; then shift; out=\"$1\"; fi\n shift\ndone\nprintf 'IP,sent,received,loss,latency,speed\\n2606:4700::1,4,4,0,80,7\\n' > \"$out\"\n"
	if err := os.WriteFile(m.BinPath(), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	result, err := m.Run(context.Background(), RunOptions{IPType: "v6", IPs: []string{"2606:4700::1"}, Config: store.SpeedTestConfig{NetworkMode: store.NetworkProxy, MaxLossRate: 1, DisableDownload: true}, WorkDir: dir, Tag: "exact"}, &captured{})
	if err != nil || len(result) != 1 || result[0].IP != "2606:4700::1" {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	args, err := os.ReadFile(filepath.Join(dir, "args.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"-ip\n2606:4700::1", "-httping", "-dd"} {
		if !strings.Contains(string(args), want) {
			t.Fatalf("args=%s", args)
		}
	}
	if strings.Contains(string(args), "-f\n") {
		t.Fatalf("default range file used: %s", args)
	}
}

func TestParseCSVRejectsMalformedMetrics(t *testing.T) {
	for _, csv := range []string{"", "IP,sent,received,loss,latency,speed\n1.1.1.1,4,4,0,NaN,2\n", "IP,sent,received,loss,latency,speed\n1.1.1.1,4,4,0,broken,2\n", "IP,sent,received,loss,latency,speed\n1.1.1.1,4\n"} {
		if _, err := ParseCSV([]byte(csv), "v4"); err == nil {
			t.Errorf("malformed CSV accepted: %q", csv)
		}
	}
}

func TestWithoutProxyEnv(t *testing.T) {
	got := withoutProxyEnv([]string{"PATH=/bin", "http_proxy=x", "HTTPS_PROXY=y", "all_proxy=z", "NO_PROXY=a", "HOME=/h"})
	if strings.Join(got, " ") != "PATH=/bin HOME=/h" {
		t.Fatalf("got %v", got)
	}
}

func TestParseCSV(t *testing.T) {
	data := "\xef\xbb\xbfIP 地址,已发送,已接收,丢包率,平均延迟,下载速度(MB/s),地区码\n" +
		"104.16.0.1,4,4,0.00,52.31,18.20,HKG\n" +
		"104.16.0.2,4,3,0.25,60.00,0.00,N/A\n"
	got, err := ParseCSV([]byte(data), "v4")
	if err != nil || len(got) != 2 {
		t.Fatalf("got %v %v", got, err)
	}
	if got[0] != (store.SpeedResult{IPType: "v4", Rank: 1, IP: "104.16.0.1", Sent: 4, Received: 4, Latency: 52.31, Speed: 18.2, Colo: "HKG"}) {
		t.Fatalf("row0 = %+v", got[0])
	}
	if got[1].Rank != 2 || got[1].LossRate != 0.25 {
		t.Fatalf("row1 = %+v", got[1])
	}
	// 旧版 6 列格式
	old := "IP 地址,已发送,已接收,丢包率,平均延迟,下载速度 (MB/s)\n1.0.0.1,4,4,0.00,10.5,3.2\n"
	got, _ = ParseCSV([]byte(old), "v4")
	if len(got) != 1 || got[0].Colo != "" || got[0].Speed != 3.2 {
		t.Fatalf("old = %+v", got)
	}
}

type captured struct{ lines, progress []string }

func (c *captured) Line(s string)     { c.lines = append(c.lines, s) }
func (c *captured) Progress(s string) { c.progress = append(c.progress, s) }

func TestPump(t *testing.T) {
	var c captured
	pump(strings.NewReader("hello\n\x1b[32m1 / 3\x1b[0m\r2 / 3\r3 / 3\ndone"), &c)
	if !reflect.DeepEqual(c.lines, []string{"hello", "3 / 3", "done"}) {
		t.Fatalf("lines = %q", c.lines)
	}
	if len(c.progress) != 1 || c.progress[0] != "1 / 3" { // 其余进度被限流
		t.Fatalf("progress = %q", c.progress)
	}
}

// 非终端模式：pb/v3 不输出 \r，进度条直接首尾相接，结束后才出现换行。
func TestPumpConcatenatedBars(t *testing.T) {
	pr, pw := io.Pipe()
	var c captured
	done := make(chan struct{})
	go func() { pump(pr, &c); close(done) }()
	pw.Write([]byte("# XIU2/CloudflareSpeedTest v2.3.5\n\n开始延迟测速\n"))
	pw.Write([]byte("0 / 64 [____] 可用: 0 "))
	time.Sleep(350 * time.Millisecond)
	pw.Write([]byte("10 / 64 [-->__] 可用: 3 20 / 64 [---->_] 可用: 7 "))
	time.Sleep(350 * time.Millisecond)
	pw.Write([]byte("64 / 64 [------] 可用: 30 \n完成\n"))
	pw.Close()
	<-done
	if !reflect.DeepEqual(c.lines, []string{"# XIU2/CloudflareSpeedTest v2.3.5", "开始延迟测速", "64 / 64 [------] 可用: 30", "完成"}) {
		t.Fatalf("lines = %q", c.lines)
	}
	if !reflect.DeepEqual(c.progress, []string{"0 / 64 [____] 可用: 0", "20 / 64 [---->_] 可用: 7"}) {
		t.Fatalf("progress = %q", c.progress)
	}
}

func TestSplitBarLine(t *testing.T) {
	cases := map[string][]string{
		"5955 / 5955 [------] 可用: 5142  开始下载测速（下限：5.00 MB/s, 数量：10, 队列：168）": {"5955 / 5955 [------] 可用: 5142", "开始下载测速（下限：5.00 MB/s, 数量：10, 队列：168）"},
		"64 / 64 [------] 可用: 30":   {"64 / 64 [------] 可用: 30"},
		"10 / 10 [------]        3": {"10 / 10 [------]        3"},
		"开始延迟测速（模式：TCP, 端口：443）":    {"开始延迟测速（模式：TCP, 端口：443）"},
	}
	for in, want := range cases {
		if got := splitBarLine(in); !reflect.DeepEqual(got, want) {
			t.Errorf("splitBarLine(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestEffectiveDownloadParamsAndStripExtraFlags(t *testing.T) {
	p, err := effectiveDownloadParams(store.SpeedTestConfig{
		ExtraArgs:     `-sl=6.5 -dn 25 --dt=20 -debug -dd=false`,
		DownloadCount: 10, // 默认值不覆盖 extra
		DownloadTime:  10, // 默认值不覆盖 extra
	})
	if err != nil {
		t.Fatal(err)
	}
	if p.disableDownload || p.minSpeed != 6.5 || p.downloadCount != 25 || p.downloadTime != 20 || !p.debug {
		t.Fatalf("effectiveParams=%+v", p)
	}

	// 结构化非默认值应覆盖 ExtraArgs
	p, err = effectiveDownloadParams(store.SpeedTestConfig{
		ExtraArgs:       `-sl 3 -dn 20 -dt 15 -dd=false`,
		MinSpeed:        8,
		DownloadCount:   5,
		DownloadTime:    30,
		DisableDownload: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !p.disableDownload || p.minSpeed != 8 || p.downloadCount != 5 || p.downloadTime != 30 {
		t.Fatalf("structured override=%+v", p)
	}

	// 未知带值参数位于已知参数之前时不应截断后续解析与剥离
	p, err = effectiveDownloadParams(store.SpeedTestConfig{
		ExtraArgs: `-custom-flag foo -sl 5 -debug -dd=false`,
	})
	if err != nil {
		t.Fatal(err)
	}
	if p.disableDownload || p.minSpeed != 5 || !p.debug {
		t.Fatalf("unknown flag before known flags=%+v", p)
	}

	// 重复 flag 后者覆盖前者；<=0 的 -dn/-dt 回落默认 10
	p, err = effectiveDownloadParams(store.SpeedTestConfig{
		ExtraArgs: `-sl 5 -sl=0 -dd -dd=false -dn=0 -dt=-3`,
	})
	if err != nil {
		t.Fatal(err)
	}
	if p.disableDownload || p.minSpeed != 0 || p.downloadCount != 10 || p.downloadTime != 10 {
		t.Fatalf("repeated/zero flags=%+v", p)
	}

	stripped, err := stripExtraFlags(`-custom-flag foo -url "https://a b/c" -sl 5 -dn=15 -dt 20 -dd=false -allip -debug`, downloadBatchStripFlags)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`-custom-flag foo`, `-url "https://a b/c"`, `-debug`} {
		if !strings.Contains(stripped, want) {
			t.Fatalf("stripped=%q missing %q", stripped, want)
		}
	}
	for _, drop := range []string{`-sl`, `-dn`, `-dt`, `-dd`, `-allip`} {
		if strings.Contains(stripped, drop) {
			t.Fatalf("stripped=%q should drop %q", stripped, drop)
		}
	}
}

func TestCalcBatchSize(t *testing.T) {
	cases := map[int]int{0: 20, 5: 20, 10: 20, 15: 13, 20: 10, 30: 6, 60: 5, 120: 5}
	for dt, want := range cases {
		if got := calcBatchSize(dt); got != want {
			t.Errorf("calcBatchSize(%d) = %d, want %d", dt, got, want)
		}
	}
}

func TestRunTwoStageBatchedEarlyStopAndCleanup(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fixture")
	}
	dir := t.TempDir()
	workDir := filepath.Join(dir, "work")
	logFile := filepath.Join(dir, "invocations.log")
	m := &Manager{Dir: dir}
	if err := os.WriteFile(m.IPFile("v4"), []byte("104.16.0.0/20\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 假 cfst：-dd 时输出 35 个有序候选；下载阶段按批次文件筛选（第 5、18、22、30 号达标），并遵守 -dn 上限
	script := fmt.Sprintf(`#!/bin/sh
dd=0
f=""
o=""
dn=10
sl=""
args="$*"
while [ "$#" -gt 0 ]; do
  case "$1" in
    -dd) dd=1 ;;
    -f) shift; f="$1" ;;
    -o) shift; o="$1" ;;
    -dn) shift; dn="$1" ;;
    -sl) shift; sl="$1" ;;
  esac
  shift
done
count=$(wc -l < "$f" | tr -d ' ')
printf 'dd=%%s count=%%s dn=%%s sl=%%s args=%%s\n' "$dd" "$count" "$dn" "$sl" "$args" >> %q
if [ "$dd" = "1" ]; then
  {
    echo 'IP,sent,received,loss,latency,speed,colo'
    i=1
    while [ "$i" -le 35 ]; do
      printf '104.16.0.%%d,4,4,0.00,%%d.00,0.00,N/A\n' "$i" "$((40 + i))"
      i=$((i + 1))
    done
  } > "$o"
  exit 0
fi
found=0
tmp="${o}.tmp"
echo 'IP,sent,received,loss,latency,speed,colo' > "$tmp"
while IFS= read -r ip; do
  [ -z "$ip" ] && continue
  spd=""
  case "$ip" in
    104.16.0.5)  spd="8.50" ;;
    104.16.0.18) spd="15.20" ;;
    104.16.0.22) spd="11.00" ;;
    104.16.0.30) spd="20.40" ;;
  esac
  if [ -n "$spd" ]; then
    printf '%%s,4,4,0.00,55.00,%%s,HKG\n' "$ip" "$spd" >> "$tmp"
    found=$((found + 1))
    if [ "$found" -ge "$dn" ]; then
      break
    fi
  fi
done < "$f"
if [ "$found" -gt 0 ]; then
  mv "$tmp" "$o"
else
  rm -f "$tmp"
fi
`, logFile)
	if err := os.WriteFile(m.BinPath(), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	var out captured
	res, err := m.Run(context.Background(), RunOptions{
		IPType:  "v4",
		Config:  store.SpeedTestConfig{DownloadCount: 3, DownloadTime: 10, MinSpeed: 5, MaxLossRate: 1, AllIP: true},
		WorkDir: workDir,
		Tag:     "t1",
	}, &out)
	if err != nil {
		t.Fatalf("Run error: %v", err)
	}
	// 目标 3 个：第 1 批（20 个）找到 2 个（.5, .18），第 2 批（15 个，-dn 1）找到第 3 个（.22）即停止
	if len(res) != 3 {
		t.Fatalf("len(res)=%d, want 3: %+v", len(res), res)
	}
	wantIPs := []string{"104.16.0.18", "104.16.0.22", "104.16.0.5"}
	for i, want := range wantIPs {
		if res[i].IP != want || res[i].Rank != i+1 {
			t.Fatalf("res[%d]=%+v, want IP=%s Rank=%d", i, res[i], want, i+1)
		}
	}

	invRaw, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatal(err)
	}
	inv := strings.Split(strings.TrimSpace(string(invRaw)), "\n")
	if len(inv) != 3 {
		t.Fatalf("expected 3 invocations (1 ping + 2 batches), got %d:\n%s", len(inv), invRaw)
	}
	if !strings.HasPrefix(inv[0], "dd=1 ") || !strings.Contains(inv[0], "-allip") || strings.Contains(inv[0], "-sl") {
		t.Fatalf("stage 1 args unexpected: %s", inv[0])
	}
	if !strings.HasPrefix(inv[1], "dd=0 count=20 dn=3 sl=5 ") || strings.Contains(inv[1], "-allip") {
		t.Fatalf("batch 1 unexpected: %s", inv[1])
	}
	if !strings.HasPrefix(inv[2], "dd=0 count=15 dn=1 sl=5 ") {
		t.Fatalf("batch 2 unexpected: %s", inv[2])
	}

	// 验证所有临时批次文件与 CSV 均已清理
	entries, err := os.ReadDir(workDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("leftover temp files in workDir: %v", entries)
	}

	// 验证 MinSpeed == 0 时只运行一次单进程
	_ = os.Remove(logFile)
	if _, err := m.Run(context.Background(), RunOptions{
		IPType:  "v4",
		Config:  store.SpeedTestConfig{DownloadCount: 3, DownloadTime: 10, MinSpeed: 0, MaxLossRate: 1},
		WorkDir: workDir,
		Tag:     "t2",
	}, &captured{}); err != nil {
		t.Fatalf("single-stage Run error: %v", err)
	}
	invRaw, _ = os.ReadFile(logFile)
	if got := len(strings.Split(strings.TrimSpace(string(invRaw)), "\n")); got != 1 {
		t.Fatalf("MinSpeed=0 expected 1 invocation, got %d:\n%s", got, invRaw)
	}
}

func TestRunTwoStageBudgetStopsAndPreservesPartialResults(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fixture")
	}
	dir := t.TempDir()
	workDir := filepath.Join(dir, "work")
	logFile := filepath.Join(dir, "batches.log")

	cur := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	m := &Manager{
		Dir: dir,
		now: func() time.Time {
			// 按已完成的下载批次数推进虚拟时间，不耦合 currentTime() 调用次数：
			// 0 批 -> t=0 (剩 30m -> batch 1 = 20)
			// 1 批 -> t=14m (剩 16m -> batch 2 = 20)
			// 2 批 -> t=28m (剩 2m -> 按 120s/10s 收窄为 12)
			// >=3 批 -> t=30m5s (预算耗尽，停止并保留部分结果)
			b, err := os.ReadFile(logFile)
			completed := 0
			if err == nil && len(strings.TrimSpace(string(b))) > 0 {
				completed = len(strings.Split(strings.TrimSpace(string(b)), "\n"))
			}
			switch completed {
			case 0:
				return cur
			case 1:
				return cur.Add(14 * time.Minute)
			case 2:
				return cur.Add(28 * time.Minute)
			default:
				return cur.Add(30*time.Minute + 5*time.Second)
			}
		},
	}
	if err := os.WriteFile(m.IPFile("v4"), []byte("104.16.0.0/16\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 阶段 1 输出 80 个候选，仅第 3、25、45 号达标（目标 10 个，凑不满）
	script := fmt.Sprintf(`#!/bin/sh
dd=0; f=""; o=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    -dd) dd=1 ;;
    -f) shift; f="$1" ;;
    -o) shift; o="$1" ;;
  esac
  shift
done
if [ "$dd" = "1" ]; then
  {
    echo 'IP,sent,received,loss,latency,speed,colo'
    i=1
    while [ "$i" -le 80 ]; do
      printf '104.16.0.%%d,4,4,0.00,%%d.00,0.00,N/A\n' "$i" "$((30 + i))"
      i=$((i + 1))
    done
  } > "$o"
  exit 0
fi
count=$(wc -l < "$f" | tr -d ' ')
echo "$count" >> %q
found=0
tmp="${o}.tmp"
echo 'IP,sent,received,loss,latency,speed,colo' > "$tmp"
while IFS= read -r ip; do
  spd=""
  case "$ip" in
    104.16.0.3)  spd="6.00" ;;
    104.16.0.25) spd="12.50" ;;
    104.16.0.45) spd="9.00" ;;
  esac
  if [ -n "$spd" ]; then
    printf '%%s,4,4,0.00,50.00,%%s,LAX\n' "$ip" "$spd" >> "$tmp"
    found=$((found + 1))
  fi
done < "$f"
if [ "$found" -gt 0 ]; then mv "$tmp" "$o"; else rm -f "$tmp"; fi
`, logFile)
	if err := os.WriteFile(m.BinPath(), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	var out captured
	res, err := m.Run(context.Background(), RunOptions{
		IPType:         "v4",
		Config:         store.SpeedTestConfig{DownloadCount: 10, DownloadTime: 10, MinSpeed: 5, MaxLossRate: 1, DownloadBudgetMinutes: 30},
		WorkDir:        workDir,
		Tag:            "budget",
		DownloadBudget: 30 * time.Minute,
	}, &out)
	if err != nil {
		t.Fatalf("Run error: %v", err)
	}
	// 验证批次大小：20, 20, 12（剩余 2m 自动收窄）
	bRaw, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatal(err)
	}
	gotCounts := strings.Split(strings.TrimSpace(string(bRaw)), "\n")
	if !reflect.DeepEqual(gotCounts, []string{"20", "20", "12"}) {
		t.Fatalf("batch sizes=%v, want [20 20 12]", gotCounts)
	}
	// 3 个达标 IP 全部保留并按速度降序排列
	if len(res) != 3 || res[0].IP != "104.16.0.25" || res[1].IP != "104.16.0.45" || res[2].IP != "104.16.0.3" {
		t.Fatalf("preserved partial results=%+v", res)
	}
	joined := strings.Join(out.lines, "\n")
	if !strings.Contains(joined, "已达下载测速时间预算") || !strings.Contains(joined, "保留已找到的 3 个达标 IP") {
		t.Fatalf("missing budget stop summary in logs:\n%s", joined)
	}
}

func TestRunTwoStageExtraArgsMinSpeedDebugFilterAndAfterPing(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fixture")
	}
	dir := t.TempDir()
	workDir := filepath.Join(dir, "work")
	m := &Manager{Dir: dir}
	if err := os.WriteFile(m.IPFile("v4"), []byte("104.16.0.0/20\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 模拟 -debug 下第 1 批（前 20 个）无达标时 cfst 吐出低速行，第 2 批（第 22 个）有真实达标 IP
	script := `#!/bin/sh
dd=0; f=""; o=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    -dd) dd=1 ;;
    -f) shift; f="$1" ;;
    -o) shift; o="$1" ;;
  esac
  shift
done
if [ "$dd" = "1" ]; then
  {
    echo 'IP,sent,received,loss,latency,speed,colo'
    i=1
    while [ "$i" -le 25 ]; do
      printf '104.16.0.%d,4,4,0.00,%d.00,0.00,N/A\n' "$i" "$((20 + i))"
      i=$((i + 1))
    done
  } > "$o"
  exit 0
fi
if grep -q '^104\.16\.0\.22$' "$f"; then
  printf 'IP,sent,received,loss,latency,speed,colo\n104.16.0.22,4,4,0.00,42.00,12.00,NRT\n' > "$o"
else
  # debug 模式下 0 达标返回低速数据，不能误当成达标
  printf 'IP,sent,received,loss,latency,speed,colo\n104.16.0.1,4,4,0.00,21.00,1.20,HKG\n104.16.0.2,4,4,0.00,22.00,0.80,HKG\n' > "$o"
fi
`
	if err := os.WriteFile(m.BinPath(), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	// 通过 ExtraArgs 传入 -sl 5 -debug，结构体 MinSpeed 为 0
	res, err := m.Run(context.Background(), RunOptions{
		IPType:  "v4",
		Config:  store.SpeedTestConfig{DownloadCount: 1, DownloadTime: 10, MaxLossRate: 1, ExtraArgs: "-sl 5 -debug"},
		WorkDir: workDir,
		Tag:     "dbg",
	}, &captured{})
	if err != nil {
		t.Fatalf("debug two-stage error: %v", err)
	}
	if len(res) != 1 || res[0].IP != "104.16.0.22" || res[0].Speed != 12.0 {
		t.Fatalf("expected only truly qualified IP, got %+v", res)
	}

	// AfterPing 返回哨兵错误时应提前中止，不进入阶段 2
	sentinel := errors.New("stop after ping")
	afterCalled := 0
	var out captured
	res, err = m.Run(context.Background(), RunOptions{
		IPType:  "v4",
		Config:  store.SpeedTestConfig{DownloadCount: 1, DownloadTime: 10, MinSpeed: 5, MaxLossRate: 1},
		WorkDir: workDir,
		Tag:     "after",
		AfterPing: func(pingRes []store.SpeedResult) error {
			afterCalled = len(pingRes)
			return sentinel
		},
	}, &out)
	if !errors.Is(err, sentinel) || res != nil || afterCalled != 25 {
		t.Fatalf("AfterPing stop: err=%v res=%+v afterCalled=%d", err, res, afterCalled)
	}
	if strings.Contains(strings.Join(out.lines, "\n"), "阶段 2") {
		t.Fatalf("should not enter stage 2 after AfterPing error:\n%s", strings.Join(out.lines, "\n"))
	}
}

func TestRunTwoStageUserCancelDiscardsPartialResults(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fixture")
	}
	dir := t.TempDir()
	workDir := filepath.Join(dir, "work")
	m := &Manager{Dir: dir}
	if err := os.WriteFile(m.IPFile("v4"), []byte("104.16.0.0/20\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	script := `#!/bin/sh
dd=0; f=""; o=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    -dd) dd=1 ;;
    -f) shift; f="$1" ;;
    -o) shift; o="$1" ;;
  esac
  shift
done
if [ "$dd" = "1" ]; then
  {
    echo 'IP,sent,received,loss,latency,speed,colo'
    i=1
    while [ "$i" -le 30 ]; do
      printf '104.16.0.%d,4,4,0.00,%d.00,0.00,N/A\n' "$i" "$((20 + i))"
      i=$((i + 1))
    done
  } > "$o"
  exit 0
fi
if grep -q '^104\.16\.0\.1$' "$f"; then
  printf 'IP,sent,received,loss,latency,speed,colo\n104.16.0.1,4,4,0.00,21.00,9.00,HKG\n' > "$o"
  exit 0
fi
sleep 5
`
	if err := os.WriteFile(m.BinPath(), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	out := &cancelOnMatch{substr: "第 1 批完成", cancel: cancel}
	res, err := m.Run(ctx, RunOptions{
		IPType:  "v4",
		Config:  store.SpeedTestConfig{DownloadCount: 5, DownloadTime: 10, MinSpeed: 5, MaxLossRate: 1},
		WorkDir: workDir,
		Tag:     "cancel",
	}, out)
	if !errors.Is(err, context.Canceled) || res != nil {
		t.Fatalf("expected context.Canceled and nil results, got err=%v res=%+v", err, res)
	}
}

type cancelOnMatch struct {
	substr string
	cancel context.CancelFunc
	lines  []string
}

func (c *cancelOnMatch) Line(s string) {
	c.lines = append(c.lines, s)
	if strings.Contains(s, c.substr) {
		c.cancel()
	}
}

func (c *cancelOnMatch) Progress(string) {}

func TestRunTwoStageEdgeCasesAndTimeoutIsolation(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fixture")
	}

	// 1. DisableDownload=true + MinSpeed > 0 不走两阶段，仅 1 次调用
	t.Run("disableDownload skips two-stage", func(t *testing.T) {
		dir := t.TempDir()
		logFile := filepath.Join(dir, "calls.log")
		m := &Manager{Dir: dir}
		_ = os.WriteFile(m.IPFile("v4"), []byte("104.16.0.0/24\n"), 0o644)
		script := fmt.Sprintf("#!/bin/sh\necho call >> %q\nwhile [ \"$#\" -gt 0 ]; do [ \"$1\" = -o ] && { shift; o=\"$1\"; }; shift; done\nprintf 'IP,sent,received,loss,latency,speed,colo\\n104.16.0.1,4,4,0,40,0,N/A\\n' > \"$o\"\n", logFile)
		_ = os.WriteFile(m.BinPath(), []byte(script), 0o755)
		res, err := m.Run(context.Background(), RunOptions{
			IPType:  "v4",
			Config:  store.SpeedTestConfig{DisableDownload: true, MinSpeed: 5, MaxLossRate: 1},
			WorkDir: filepath.Join(dir, "w"),
			Tag:     "dd",
		}, &captured{})
		if err != nil || len(res) != 1 {
			t.Fatalf("res=%+v err=%v", res, err)
		}
		raw, _ := os.ReadFile(logFile)
		if got := len(strings.Split(strings.TrimSpace(string(raw)), "\n")); got != 1 {
			t.Fatalf("expected 1 call, got %d", got)
		}
	})

	// 2. 阶段 1 返回 0 候选 -> 直接返回空，不进阶段 2
	t.Run("stage 1 empty candidates", func(t *testing.T) {
		dir := t.TempDir()
		m := &Manager{Dir: dir}
		_ = os.WriteFile(m.IPFile("v4"), []byte("104.16.0.0/24\n"), 0o644)
		_ = os.WriteFile(m.BinPath(), []byte("#!/bin/sh\nexit 0\n"), 0o755)
		var out captured
		res, err := m.Run(context.Background(), RunOptions{
			IPType:  "v4",
			Config:  store.SpeedTestConfig{MinSpeed: 5, MaxLossRate: 1},
			WorkDir: filepath.Join(dir, "w"),
			Tag:     "empty",
		}, &out)
		if err != nil || len(res) != 0 {
			t.Fatalf("res=%+v err=%v", res, err)
		}
		if strings.Contains(strings.Join(out.lines, "\n"), "阶段 2") {
			t.Fatalf("should not enter stage 2 when stage 1 is empty")
		}
	})

	// 3. downloadTime > budget（120s > 1m）时第 1 批仍至少测 1 个 IP，预算耗尽 0 达标返回 nil,nil
	t.Run("budget smaller than dt tests at least 1 and handles zero qualified", func(t *testing.T) {
		dir := t.TempDir()
		logFile := filepath.Join(dir, "sizes.log")
		cur := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
		m := &Manager{
			Dir: dir,
			now: func() time.Time {
				b, _ := os.ReadFile(logFile)
				if len(strings.TrimSpace(string(b))) == 0 {
					return cur
				}
				return cur.Add(2 * time.Minute)
			},
		}
		_ = os.WriteFile(m.IPFile("v4"), []byte("104.16.0.0/24\n"), 0o644)
		script := fmt.Sprintf(`#!/bin/sh
dd=0; f=""; o=""
while [ "$#" -gt 0 ]; do case "$1" in -dd) dd=1;; -f) shift; f="$1";; -o) shift; o="$1";; esac; shift; done
if [ "$dd" = "1" ]; then
  printf 'IP,sent,received,loss,latency,speed,colo\n104.16.0.1,4,4,0,30,0,N/A\n104.16.0.2,4,4,0,35,0,N/A\n' > "$o"
  exit 0
fi
wc -l < "$f" | tr -d ' ' >> %q
`, logFile)
		_ = os.WriteFile(m.BinPath(), []byte(script), 0o755)
		var out captured
		res, err := m.Run(context.Background(), RunOptions{
			IPType:         "v4",
			Config:         store.SpeedTestConfig{DownloadCount: 5, DownloadTime: 120, MinSpeed: 5, MaxLossRate: 1},
			WorkDir:        filepath.Join(dir, "w"),
			Tag:            "small",
			DownloadBudget: time.Minute,
		}, &out)
		if err != nil || len(res) != 0 {
			t.Fatalf("res=%+v err=%v", res, err)
		}
		raw, _ := os.ReadFile(logFile)
		if strings.TrimSpace(string(raw)) != "1" {
			t.Fatalf("expected single batch of size 1, got %q", raw)
		}
		if !strings.Contains(strings.Join(out.lines, "\n"), "未找到满足速度下限的 IP") {
			t.Fatalf("missing zero-qualified budget log:\n%s", strings.Join(out.lines, "\n"))
		}
	})

	// 4. 单批内部硬超时（父 ctx 仍健康）保留此前达标结果且父 ctx 未过期
	t.Run("batch hard timeout preserves partial while parent ctx stays healthy", func(t *testing.T) {
		dir := t.TempDir()
		m := &Manager{Dir: dir, batchGrace: 200 * time.Millisecond}
		_ = os.WriteFile(m.IPFile("v4"), []byte("104.16.0.0/24\n"), 0o644)
		// 阶段 1 输出 25 个 IP；第 1 批（20 个）找到 1 个达标 IP；第 2 批（5 个）挂起触发 batchCtx 硬超时
		script := `#!/bin/sh
dd=0; f=""; o=""
while [ "$#" -gt 0 ]; do case "$1" in -dd) dd=1;; -f) shift; f="$1";; -o) shift; o="$1";; esac; shift; done
if [ "$dd" = "1" ]; then
  {
    echo 'IP,sent,received,loss,latency,speed,colo'
    i=1
    while [ "$i" -le 25 ]; do printf '104.16.0.%d,4,4,0,%d,0,N/A\n' "$i" "$((20+i))"; i=$((i+1)); done
  } > "$o"
  exit 0
fi
if grep -q '^104\.16\.0\.1$' "$f"; then
  printf 'IP,sent,received,loss,latency,speed,colo\n104.16.0.1,4,4,0,21,11.50,HKG\n' > "$o"
  exit 0
fi
sleep 15
`
		_ = os.WriteFile(m.BinPath(), []byte(script), 0o755)
		parentCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		var out captured
		res, err := m.Run(parentCtx, RunOptions{
			IPType:         "v4",
			Config:         store.SpeedTestConfig{DownloadCount: 5, DownloadTime: 1, MinSpeed: 5, MaxLossRate: 1},
			WorkDir:        filepath.Join(dir, "w"),
			Tag:            "btimeout",
			DownloadBudget: 5 * time.Minute,
		}, &out)
		if err != nil {
			t.Fatalf("expected preserved partial results, got err=%v", err)
		}
		if parentCtx.Err() != nil {
			t.Fatalf("parent ctx should stay healthy, got %v", parentCtx.Err())
		}
		if len(res) != 1 || res[0].IP != "104.16.0.1" {
			t.Fatalf("res=%+v", res)
		}
		if !strings.Contains(strings.Join(out.lines, "\n"), "第 2 批下载测速超时，保留此前已测出的 1 个达标 IP") {
			t.Fatalf("missing batch timeout notice:\n%s", strings.Join(out.lines, "\n"))
		}
	})

	// 5. 父 ctx 自身 DeadlineExceeded 时绝不吞错（避免下游复用过期 ctx）
	t.Run("parent deadline exceeded is not swallowed", func(t *testing.T) {
		dir := t.TempDir()
		m := &Manager{Dir: dir, batchGrace: 30 * time.Second}
		_ = os.WriteFile(m.IPFile("v4"), []byte("104.16.0.0/24\n"), 0o644)
		script := `#!/bin/sh
dd=0; f=""; o=""
while [ "$#" -gt 0 ]; do case "$1" in -dd) dd=1;; -f) shift; f="$1";; -o) shift; o="$1";; esac; shift; done
if [ "$dd" = "1" ]; then
  {
    echo 'IP,sent,received,loss,latency,speed,colo'
    i=1
    while [ "$i" -le 25 ]; do printf '104.16.0.%d,4,4,0,%d,0,N/A\n' "$i" "$((20+i))"; i=$((i+1)); done
  } > "$o"
  exit 0
fi
if grep -q '^104\.16\.0\.1$' "$f"; then
  printf 'IP,sent,received,loss,latency,speed,colo\n104.16.0.1,4,4,0,21,11.50,HKG\n' > "$o"
  exit 0
fi
sleep 10
`
		_ = os.WriteFile(m.BinPath(), []byte(script), 0o755)
		parentCtx, cancel := context.WithTimeout(context.Background(), 600*time.Millisecond)
		defer cancel()
		res, err := m.Run(parentCtx, RunOptions{
			IPType:         "v4",
			Config:         store.SpeedTestConfig{DownloadCount: 5, DownloadTime: 10, MinSpeed: 5, MaxLossRate: 1},
			WorkDir:        filepath.Join(dir, "w"),
			Tag:            "pdeadline",
			DownloadBudget: 5 * time.Minute,
		}, &captured{})
		if !errors.Is(err, context.DeadlineExceeded) || res != nil {
			t.Fatalf("expected parent context.DeadlineExceeded and nil res, got err=%v res=%+v", err, res)
		}
	})

	// 6. 单批非超时异常退出直接报错
	t.Run("batch non-timeout failure returns error", func(t *testing.T) {
		dir := t.TempDir()
		m := &Manager{Dir: dir}
		_ = os.WriteFile(m.IPFile("v4"), []byte("104.16.0.0/24\n"), 0o644)
		script := `#!/bin/sh
dd=0; o=""
while [ "$#" -gt 0 ]; do case "$1" in -dd) dd=1;; -o) shift; o="$1";; esac; shift; done
if [ "$dd" = "1" ]; then
  printf 'IP,sent,received,loss,latency,speed,colo\n104.16.0.1,4,4,0,21,0,N/A\n' > "$o"
  exit 0
fi
exit 2
`
		_ = os.WriteFile(m.BinPath(), []byte(script), 0o755)
		_, err := m.Run(context.Background(), RunOptions{
			IPType:  "v4",
			Config:  store.SpeedTestConfig{DownloadCount: 2, DownloadTime: 10, MinSpeed: 5, MaxLossRate: 1},
			WorkDir: filepath.Join(dir, "w"),
			Tag:     "fail",
		}, &captured{})
		if err == nil || !strings.Contains(err.Error(), "cfst 异常退出") {
			t.Fatalf("expected cfst exit error, got %v", err)
		}
	})
}
