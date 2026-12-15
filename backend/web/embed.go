package web

import "embed"

// dist 目录由前端 `npm run build` 生成（vite outDir 指向本目录）。
// 当尚未构建前端时，dist 下保留占位 index.html，保证 go:embed 编译通过。
//
//go:embed all:dist
var Dist embed.FS
