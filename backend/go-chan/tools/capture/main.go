// capture — golden 等价验证的「重新生成」adapter（候选 B）。
//
// 在 rust-chan 上逐个运行打印类测试（--exact --nocapture --test-threads=1），
// 把输出规范化后写入 go-chan/testdata/golden/。Go 侧由 golden_test.go
// （「断言」adapter）用同一套规范化格式逐字节比较。
//
// 用法（在 go-chan 目录下）：
//
//	go run ./tools/capture
//
// 规范化仅消除 Rust HashMap 随机打印序（k: v 对按 key 排序）与测试框架
// 粘连的尾巴，不改变任何数据。所有路径与命令均为本文件内的字面量常量。
package main

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const rustDir = `D:\deepseekhar\chanlun\rust-chan` // 与 tools/extract_arrays.py 同款锚点
const demoSrc = `D:\deepseekhar\chanlun\rust-chan\src\tests\demo.rs.sample`
const demoDst = `D:\deepseekhar\chanlun\rust-chan\src\tests\demo.rs`
const goldenDir = `testdata\golden` // 相对 go-chan（go run 的工作目录）

var sigMapRe = regexp.MustCompile(`Some\(\{([^}]*)\}\)`)
var framePrefixRe = regexp.MustCompile(`^test tests::\S+ \.\.\. `) // 测试输出粘连在框架前缀之后
var frameSuffixRe = regexp.MustCompile(`(ok|FAILED)$`)             // 末尾无换行时框架结果粘连在 payload 后

// sortSigMaps 将输出行内所有 Some({k: V, ...}) 的键值对按 key 排序
func sortSigMaps(s string) string {
	return sigMapRe.ReplaceAllStringFunc(s, func(m string) string {
		body := sigMapRe.FindStringSubmatch(m)[1]
		body = strings.TrimSpace(body)
		if body == "" {
			return m
		}
		pairs := strings.Split(body, ",")
		sort.Slice(pairs, func(i, j int) bool {
			ki, _ := strconv.Atoi(strings.TrimSpace(strings.SplitN(pairs[i], ":", 2)[0]))
			kj, _ := strconv.Atoi(strings.TrimSpace(strings.SplitN(pairs[j], ":", 2)[0]))
			return ki < kj
		})
		for i := range pairs {
			pairs[i] = strings.TrimSpace(pairs[i])
		}
		return "Some({" + strings.Join(pairs, ", ") + "})"
	})
}

// normLine 去掉粘连的测试框架输出 + signals map 排序
func normLine(line string) string {
	line = framePrefixRe.ReplaceAllString(line, "")
	line = strings.TrimRight(line, " \r")
	line = frameSuffixRe.ReplaceAllString(line, "")
	return strings.TrimRight(sortSigMaps(line), " ")
}

// pick 取以 prefixes 开头（规范化后）的行
func pick(out string, prefixes ...string) []string {
	var lines []string
	for _, l := range strings.Split(out, "\n") {
		nl := normLine(l)
		for _, p := range prefixes {
			if strings.HasPrefix(nl, p) {
				lines = append(lines, nl)
				break
			}
		}
	}
	return lines
}

// runCargo 运行单个 cargo 测试并返回 stdout（filter 为本文件内的字面量常量）
func runCargo(filter string) (string, error) {
	cmd := exec.Command("cargo", "test", "--lib", filter, "--", "--exact", "--nocapture", "--test-threads=1")
	cmd.Dir = rustDir
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("cargo test %s: %v\n%s", filter, err, stderr.String())
	}
	return string(out), nil
}

func die(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	// 经 panic 退出而非 os.Exit，保证 main 里的 defer 清理（demo.rs）仍会执行
	panic(fmt.Sprintf(format, args...))
}

func writeGolden(name string, lines []string) {
	path := goldenDir + string(os.PathSeparator) + name
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		die("写入 %s 失败: %v", path, err)
	}
	fmt.Fprintf(os.Stderr, "written: %s (%d lines)\n", path, len(lines))
}

func capture(filter string, prefixes ...string) []string {
	out, err := runCargo(filter)
	if err != nil {
		die("%v", err)
	}
	lines := pick(out, prefixes...)
	if len(lines) == 0 {
		die("未捕获到 %v 前缀的输出（filter=%s）", prefixes, filter)
	}
	return lines
}

func main() {
	if _, err := os.Stat(rustDir); err != nil {
		die("未找到 rust-chan: %s", rustDir)
	}
	if err := os.MkdirAll(goldenDir, 0o755); err != nil {
		die("创建 golden 目录失败: %v", err)
	}
	// rust-chan 的测试编译需要 src/tests/demo.rs（仓库只带 demo.rs.sample）
	createdDemo := false
	if _, err := os.Stat(demoDst); os.IsNotExist(err) {
		data, err := os.ReadFile(demoSrc)
		if err != nil {
			die("读取 demo.rs.sample 失败: %v", err)
		}
		if err := os.WriteFile(demoDst, data, 0o644); err != nil {
			die("写入 demo.rs 失败: %v", err)
		}
		createdDemo = true
	}
	defer func() {
		if createdDemo {
			_ = os.Remove(demoDst)
		}
	}()

	writeGolden("dapan_monthly.txt", capture("tests::market_tests::test_zigzag_dapan_monthly", "zigzag: "))
	writeGolden("dapan_30m.txt", capture("tests::market_tests::dapan_30_minutes", "Zigzag: "))
	writeGolden("average_idx.txt", capture("tests::market_tests::test_average_idx", "Zigzag: "))
	writeGolden("second_high_bi.txt", capture("tests::market_tests::test_second_high_bi", "Zigzag: ["))
	writeGolden("pivot_demo.txt", capture("tests::market_tests::pivot_demo", "pivots: ", "signals: "))

	// fx_indexes（market_tests::sample 的 market 行，按 key 排序）
	fx := capture("tests::market_tests::sample", "market: {")
	raw := strings.TrimPrefix(fx[0], "market: {")
	raw = strings.TrimSuffix(raw, "}")
	pairs := strings.Split(raw, ",")
	sort.Slice(pairs, func(i, j int) bool {
		ki, _ := strconv.Atoi(strings.TrimSpace(strings.SplitN(pairs[i], ":", 2)[0]))
		kj, _ := strconv.Atoi(strings.TrimSpace(strings.SplitN(pairs[j], ":", 2)[0]))
		return ki < kj
	})
	for i := range pairs {
		pairs[i] = strings.TrimSpace(pairs[i])
	}
	writeGolden("fx_sample.txt", []string{"market: {" + strings.Join(pairs, ", ") + "}"})

	// pivot_tests 的 8 个 entry 用例（分节，保持 entry 顺序）
	sections := []string{
		"test_pivot_empty", "test_pivot_empty_multi_a0", "test_pivot_1_pivot",
		"test_pivot_1_pivot_3s", "test_pivot_2_down", "test_pivot_1_extended",
		"test_pivot_1_extended_3b", "sample",
	}
	var lines []string
	for _, section := range sections {
		lines = append(lines, "### "+section)
		lines = append(lines, capture("tests::pivot_tests::"+section,
			"entry:", "extended:", "poles:", "stained poles:")...)
	}
	writeGolden("pivot_entries.txt", lines)

	fmt.Fprintln(os.Stderr, "golden 重新生成完成")
}
