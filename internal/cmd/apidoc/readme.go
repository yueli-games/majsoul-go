package main

import (
	"bytes"
	"fmt"
	"os"

	"github.com/yueli-games/majsoul-go/catalog"
	"github.com/yueli-games/majsoul-go/internal/spec"
)

// Keep public counts and the version tag in sync without regenerating prose.
func countsBlock(path string, render func(*bytes.Buffer, catalog.Counts)) []byte {
	const start = "<!-- BEGIN SDK COUNTS -->"
	const end = "<!-- END SDK COUNTS -->"
	doc, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	prefix, tail, found := bytes.Cut(doc, []byte(start))
	_, suffix, closed := bytes.Cut(tail, []byte(end))
	if !found || !closed || bytes.Count(doc, []byte(start)) != 1 || bytes.Count(doc, []byte(end)) != 1 {
		fmt.Fprintln(os.Stderr, "expected a single SDK counts block in", path)
		os.Exit(1)
	}

	var out bytes.Buffer
	out.Write(prefix)
	fmt.Fprintln(&out, start)
	render(&out, catalog.Summarize(catalog.List()))
	out.WriteString(end)
	out.Write(suffix)
	return out.Bytes()
}

func readme(out *bytes.Buffer, c catalog.Counts) {
	modules := map[string]bool{}
	for _, m := range catalog.List() {
		if m.Implemented() {
			modules[m.Module] = true
		}
	}
	pending := catalog.Summarize(catalog.List(catalog.StatusPending))
	fmt.Fprintf(out, "**%d 个不同的 RPC 已有可调用的 Go 方法**，分布在 %d 个模块中。包括 %d 个查询、%d 个需要单独授权的操作和 %d 个会话接口。\n\n",
		c.Implemented, len(modules), c.Read, c.Write, c.Session)
	fmt.Fprintf(out, "目录共 %d 项。实测状态只统计客户端包 `%s` 和资源 `%s`。旧版本结果可用 `api -history` 查看。\n\n", c.Total, catalog.PackageVersion, catalog.ResourceVersion)
	fmt.Fprint(out, "| 标签 | Go 常量 | 数量 | 调用情况 |\n| --- | --- | ---: | --- |\n")
	fmt.Fprintf(out, "| `verified` | `catalog.StatusVerified` | %d | 真实服务成功返回，SDK 已解析 |\n", c.Verified)
	fmt.Fprintf(out, "| `pending` | `catalog.StatusPending` | %d | 已有实现，%d 个查询、%d 个操作和 %d 个会话接口待当前版本实测 |\n", c.Pending, pending.Read, pending.Write, pending.Session)
	fmt.Fprintf(out, "| `rejected` | `catalog.StatusRejected` | %d | 已发起真实调用，服务器拒绝，保留日期和错误码 |\n", c.Rejected)
	fmt.Fprintf(out, "| `listed` | `catalog.StatusListed` | %d | 有签名，没有调用入口，`Method.Reason` 标明原因 |\n", c.Listed)
	fmt.Fprintf(out, "| `archived` | `catalog.StatusArchived` | %d | 只在历史对照快照出现，没有调用入口 |\n", c.Archived)
}

func verification(out *bytes.Buffer, c catalog.Counts) {
	methods, err := spec.Methods()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	handwritten := 0
	for _, m := range methods {
		if m.Handwritten != "" {
			handwritten++
		}
	}
	fmt.Fprintf(out, "国际服中文 WebGL 包 `%s`，资源 `%s`。按不同的协议方法计数，与[接口索引](api.md)和 [README](../README.md) 同步生成。\n\n", catalog.PackageVersion, catalog.ResourceVersion)
	fmt.Fprintf(out, "目录共 %d 项，其中 %d 项属于当前协议，%d 项已归档。[仅收录签名的 %d 项](listed.md)没有调用入口。\n\n", c.Total, c.Total-c.Archived, c.Archived, c.Listed)
	fmt.Fprintf(out, "离线模拟覆盖全部 %d 个可调用方法，包括 %d 个手写入口和 %d 个生成方法。下表只统计当前版本的真实调用。\n\n", c.Implemented, handwritten, c.Implemented-handwritten)
	fmt.Fprint(out, "| 实测状态 | 查询 | 操作 | 会话 | 合计 |\n| --- | ---: | ---: | ---: | ---: |\n")
	for _, status := range []catalog.Status{catalog.StatusVerified, catalog.StatusRejected, catalog.StatusPending} {
		n := catalog.Summarize(catalog.List(status))
		fmt.Fprintf(out, "| `%s` | %d | %d | %d | %d |\n", status, n.Read, n.Write, n.Session, n.Total)
	}
}
