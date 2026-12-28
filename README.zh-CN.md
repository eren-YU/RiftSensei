[English](README.md) | **简体中文**

# RiftSensei

单二进制《英雄联盟》空间复盘工作台与官方 3D 回放导播器。

无 Electron，无内存读取，无 DLL 注入，无对局内叠加层。一个静态编译的 Go 可执行文件（`CGO_ENABLED=0`）内嵌完整 React 19 复盘工作室，macOS / Linux 离线即开即用，Windows 只读直连国服 10 大区与外服 16 大区官方客户端接口。

![RiftSensei 空间复盘演示](docs/assets/showcase.gif)

---

## 零安装在线 Web Demo

每次推送至 `main` 均通过 GitHub Actions 自动构建纯静态版本（`cd web && pnpm build:pages` → `dist-pages/`）并部署至 GitHub Pages。无需下载客户端或安装游戏，即可在浏览器内体验内置 5 场 S16（26.24）空间复盘沙盒、胜率曲线拐点标绘、按住 `Tab` 历史装备回溯与 `⌘K` 指令台。

在线演示版现已支持**浏览器直连 BYOK**：密钥仅保存于当前浏览器 `localStorage`（支持一键清空），可直连 **Gemini**、**OpenAI**、**DeepSeek**、浏览器直连 **Anthropic** 与已开启 CORS 的本地 **Ollama**。

---

## 核心能力

### 暗黑石墨峡谷地形与事件锚定轨迹

- 10s 后端采样帧在前端以 60fps 线性插值还原 10 名英雄走位、血量与经济变化，绘制于低饱和石墨质感召唤师峡谷地形之上，并附带事件锚定移动轨迹。
- Logistic 胜率曲线（`wpPct`）自动标定 Top-3 生死拐点（间距 `>= 60s`），叠加翠绿虚线 `optimal` 与绯红实线 `actual` 矢量箭头；暗色描边晕圈确保密集团战中 100% 可读，野区文字标签在英雄接近时自动淡出避让。
- 任意秒数按住 `Tab` 即时回看 5v5 历史战绩、经济差、未花金币泄露与按合成阶梯排序的 6 格装备栏。

![RiftSensei 空间复盘舞台](docs/assets/studio-stage.png)

![RiftSensei Tab 5v5 历史面板](docs/assets/studio-tab.png)

### 实机战绩自动同步、沙盒隔离与 `.rofl` 原生回放

- **首次连接同步与后台节流补全**：挂载客户端后按 `historySyncLimit`（`10` / `20` / `50`，默认 `20`）自动同步最近对局摘要，并在侧边栏刷新按钮（`POST /api/matches/sync`）支持手动重拉；后台补全器以 `1.5s` 间隔逐场拉取 10s 空间轨迹，对局 `InProgress` 期间自动暂停。
- **沙盒自动隔离**：一旦检测到实机或导入的真实对局，自动隐藏 5 场内置沙盒演示（可在设置中心通过 `showSandboxMatches` 重新开启）。
- **纯 Go 原生 `.rofl` 解析与拖拽导入**：零依赖头/尾有界扫描（`< 1 MiB` 内存占用，兼容 ROFL v1 / ROFL2），启动时自动发现本地 `Replays` 目录，支持将 `.rofl` 直接拖入窗口导入；在线时自动升级为 SGP/LCU 完整轨迹，离线优雅降级为仅元数据视图，且在 Windows 下 LCU 离线时支持直启本地 `.rofl` 回放。

### 一键官方 `127.0.0.1:2999` 3D 回放导播与 Live Follow

- 按 `Enter` 调用 Riot 官方本地回放接口（`https://127.0.0.1:2999/replay/*`），默认预滚 `5s`、`0.5×` 慢放并将等距镜头精准对准拐点坐标。
- **Live Follow** 实时跟随官方 `.rofl` 回放进度，同步驱动 2D 空间沙盘与时间轴。
- 内置 **5 标签页设置中心**（`⌘,` / `Ctrl+,`）：涵盖舞台与导播默认值、客户端路径与 `EnableReplayApi=1/0` 双向开关（自动生成 `.bak` 备份）、AI 偏好与 `autoPostGameAudit`（默认关闭）/ `mainRole` / `coachNote` 注入 / 一键清空 API Key、存储统计清理与信条 JSON 导入导出、以及 `openBrowserOnLaunch` 与 Windows 零 CGO 注册表静默托盘自启。

### 多场进化画像（`G`）

- 按 `G` 切换多场进化画像（`GET /api/evolution`），跨对局聚合**死亡空间热力点**、**高未花金币阵亡**、按时间排序的 **`GD@14` 趋势**、**信条违背排行榜**以及确认后执行的批量回溯审片。
- 点击任意热力点、趋势节点或违背记录，即可直接跳入对应对局与准确时间戳。

### 通用流式 BYOK 战术大脑

- 本机直连用户自备密钥（无任何第三方中转服务器）的 **Gemini**、**Anthropic Claude**、**OpenAI**、**DeepSeek** 或本地 **Ollama** 网关。
- **`AI 解帧`（`F`）**：针对当前定格时刻与走位帧在舞台侧边流式输出战术拆解。
- **纯语义审片（`R`）**：将压缩时间轴、回城/未花金币窗口、阵亡事件与拐点连同启用信条一并交由用户模型审片，拒绝任何硬编码伪装的假 AI 结论。
- **战术指令台（`⌘K` / `Ctrl+K`）**：支持 6 项工具调用（`inspect_timeline_window`、`seek_replay_director`、`list_tactical_rules`、`save_tactical_rule`、`get_pool_summary`、`draw_tactical_vectors`）、自然语言私人信条管理与 B 站字幕/笔记提纯。

![RiftSensei 战术指令台](docs/assets/studio-cmdk.png)

### 170+ 英雄 / 200+ 装备离线全量库与 LCU 热同步

- 零依赖内置 S16（26.24）全量英雄与装备元数据（含 `From` 递归合成公式），准确消耗基础小件以还原历史 6 格成装状态。
- 实机运行时自动通过 LCU `/lol-game-data/assets/v1/*` 动态同步新版本数据，无需重新编译。
- 英雄与装备图标经 CommunityDragon / DataDragon 本地磁盘缓存，离线时自动回退至 `200 OK` 极简几何 SVG，永不破图。

---

## 单二进制零安装下载

每个 `v*` 版本标签自动构建以下产物并附带 `SHA256SUMS.txt`：

| 平台 | 文件名 | 说明 |
| --- | --- | --- |
| Windows x64 | `riftsensei-windows-amd64.exe` | 静默系统托盘驻留（`-H=windowsgui`），内嵌几何 `RS` `.syso` 图标，双击多开自动唤醒已有窗口 |
| macOS Apple Silicon | `riftsensei-darwin-arm64` | M 系列离线沙盒或实机 LCU 直连 |
| macOS Intel | `riftsensei-darwin-amd64` | x86-64 Mac 离线沙盒或实机 LCU 直连 |
| Linux x64 | `riftsensei-linux-amd64` | 离线沙盒、JSON 导入复盘与本地 Ollama 工作流 |

校验下载完整性：

```bash
# macOS
shasum -a 256 -c SHA256SUMS.txt

# Linux
sha256sum -c SHA256SUMS.txt
```

```powershell
# Windows (PowerShell)
Get-FileHash .\riftsensei-windows-amd64.exe -Algorithm SHA256
```

---

## 快捷键

| 快捷键 | 功能 |
| --- | --- |
| `Space` | 播放 / 暂停时间轴 |
| `J` / `K` | 切换下一场 / 上一场对局（遵循 Linear / Vim 方向） |
| `1` / `2` / `3` | 跳转 Top-3 拐点并叠加矢量标绘 |
| `←` / `→` | 后退 / 前进 `5s`（按住 `Shift` 为 `±15s`） |
| `Enter` | 触发官方 3D 回放导播（预滚 `5s`，`0.5×` 慢放） |
| `Tab` | 按住查看当前时刻 5v5 实时装备、经济与未花金币面板 |
| `F` | 触发舞台 `AI 解帧` 流式战术分析 |
| `M` | 切换峡谷地形纹理 / 极简线稿底图 |
| `R` | 执行纯语义 BYOK 信条审片 |
| `G` | 切换多场进化画像 |
| `?` | 打开快捷键速查面板（另有非阻塞新手引导提示胶囊） |
| `⌘K` / `Ctrl+K` | 打开战术指令台（拷问 / 私人信条与提纯） |
| `⌘,` / `Ctrl+,` | 打开 5 标签页设置中心（BYOK、`EnableReplayApi=1/0`、存储与自启） |
| `[` | 展开 / 收起左侧对局栏 |
| `Esc` | 关闭当前浮层或清除矢量标绘 |

---

## 快速开始

### Windows（实机客户端 + 托盘模式）

1. 启动并登录《英雄联盟》客户端。RiftSensei 会自动通过 `lockfile` 或 `LeagueClientUx.exe` 命令行参数发现只读 LCU 接口（覆盖 **10 个腾讯国服** 与 **16 个外服** SGP 集群）。
2. 双击运行 `riftsensei-windows-amd64.exe`：程序无黑框静默驻留系统托盘并自动打开浏览器；重复双击将直接唤醒已有页面，不会启动重复后台进程。
3. 首次启用 3D 回放导播时，按 `⌘,` / `Ctrl+,` 一键开启 `EnableReplayApi=1`（写入前自动备份 `Config/game.cfg.bak`）。
4. 选择对局，按 `1` / `2` / `3` 定位拐点，再按 `Enter` 跳转官方 `.rofl` 回放对应秒数与视角。

### macOS / Linux（离线沙盒模式）

```bash
chmod +x riftsensei-darwin-arm64
./riftsensei-darwin-arm64
```

访问 `http://127.0.0.1:18765` 即可体验内置 5 场 S16 沙盒对局；按 `⌘,` 配置 Gemini、Claude、OpenAI、DeepSeek 或本地 Ollama。

### 启动参数

| 参数 | 默认值 | 用途 |
| --- | --- | --- |
| `--port` | `18765` | `127.0.0.1` 起始监听端口（被占用时自动递增至 `18800`） |
| `--no-open` | `false` | 启动时不自动打开浏览器 |
| `--no-wake` | `false` | 禁止唤醒已有运行中的实例 |
| `--data-dir` | `~/.riftsensei` | 覆盖本地配置、信条与审片记录存储目录 |
| `--sandbox` | `false` | 强制以离线沙盒演示模式启动 |
| `--console` | `false` | 精简控制台启动诊断输出 |

### 从源码构建

前置依赖：Go `1.22+`、Node.js `22+`、pnpm `10+`。

```bash
# 构建内嵌前端与多平台发布二进制
./scripts_build/build_release.sh

# 构建 GitHub Pages 纯静态 Web Demo（dist-pages/）
cd web && pnpm install --frozen-lockfile && pnpm build:pages

# Go 静态检查与竞态测试
go vet ./...
go test -race -count=1 ./...
```

---

## 安全与文档

RiftSensei 仅绑定 `127.0.0.1` 回环地址，API Key 以 `0600` 权限仅保存在本地 `~/.riftsensei/config.json`（接口响应全程脱敏），对局 `InProgress` 期间静默休眠，零内存读取、零 DLL 注入。

- [SECURITY.md](SECURITY.md) — 双重零封与隐私白皮书（含完整 26 个 SGP 集群与网络白名单、1 行自审计命令）
- [docs/PROTOCOL.md](docs/PROTOCOL.md) — HTTP API 契约、LCU/SGP 发现、3D 镜头映射与 BYOK 工具调用规范
- [CONTRIBUTING.md](CONTRIBUTING.md) — 代码架构、开发流程与 5 条反膨胀设计法则
- [LICENSE](LICENSE) — MIT 开源协议
