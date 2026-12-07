package config

// Version 产品版本号；可用 -ldflags "-X server/internal/config.Version=..." 在构建时覆盖。
// 与 web/package.json / git tag 对齐（如 2.6.0）。
var Version = "3.2.16-beta.0"

// ProjectURL 开源仓库地址。
const ProjectURL = "https://github.com/fe-spark/EcoHub"
