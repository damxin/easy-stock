# -*- coding: utf-8 -*-
"""从 rust-chan/src/tests/market_tests.rs 机械提取大数组，生成 go-chan/testdata_test.go。

用法: python -I tools/extract_arrays.py （在 go-chan 目录下执行）
生成的 testdata_test.go 与 Rust 测试数据逐字一致（仅去掉 f32 后缀）。
"""
import io, os, sys

SRC = os.path.join("D:", os.sep, "deepseekhar", "chanlun", "rust-chan", "src", "tests", "market_tests.rs")
DST = os.path.join("D:", os.sep, "deepseekhar", "chanlun", "go-chan", "testdata_test.go")

text = io.open(SRC, encoding="utf-8").read()

def fn_body(name):
    key = "fn " + name + "()"
    start = text.index(key)
    start = text.index("{", start) + 1
    depth = 1
    i = start
    while depth > 0:
        c = text[i]
        if c == "{":
            depth += 1
        elif c == "}":
            depth -= 1
        i += 1
    return text[start:i]

def numeric_lists(block):
    """all [...] groups whose comma-separated items are all numeric literals"""
    out = []
    i = 0
    while True:
        a = block.find("[", i)
        if a < 0:
            break
        b = block.find("]", a)
        if b < 0:
            break
        body = block[a + 1:b].strip()
        i = b + 1
        if not body:
            continue
        items = [x.strip() for x in body.split(",") if x.strip()]
        ok = True
        for x in items:
            y = x[:-3] if x.endswith("f32") else x
            if not y:
                ok = False
                break
            if y[0] == "-":
                y = y[1:]
            if not y.replace(".", "", 1).isdigit():
                ok = False
                break
        if ok:
            out.append([x[:-3] if x.endswith("f32") else x for x in items])
    return out

go_names = {
    "zigzag": ("dataZigzagHigh", "dataZigzagLow"),
    "zigzag_gap": ("dataZigzagGapHigh", "dataZigzagGapLow"),
    "zigzag_dapan": ("dataZigzagDapanHigh", "dataZigzagDapanLow"),
    "test_zigzag_dapan_monthly": ("dataDapanMonthlyHigh", "dataDapanMonthlyLow"),
    "test_average_idx": ("dataAverageIdxHigh", "dataAverageIdxLow"),
    "dapan_30_minutes": ("dataDapan30mHigh", "dataDapan30mLow"),
    "sample": ("dataSampleHigh", "dataSampleLow"),
    "test_second_high_bi": ("dataSecondHighHigh", "dataSecondHighLow"),
}

lines = ["// 本文件由 rust-chan/src/tests/market_tests.rs 机械提取生成（tools/extract_arrays.py），数据逐字一致。",
         "package gochan", ""]
for fn, (hn, ln) in go_names.items():
    ls = numeric_lists(fn_body(fn))
    if len(ls) < 2:
        sys.exit("FAIL: %s found %d numeric lists" % (fn, len(ls)))
    print("%s: high=%d low=%d" % (fn, len(ls[0]), len(ls[1])), file=sys.stderr)
    lines.append("var " + hn + " = []float32{" + " ".join(x + "," for x in ls[0]) + "}")
    lines.append("")
    lines.append("var " + ln + " = []float32{" + " ".join(x + "," for x in ls[1]) + "}")
    lines.append("")

io.open(DST, "w", encoding="utf-8", newline="\n").write("\n".join(lines))
print("written: " + DST, file=sys.stderr)
