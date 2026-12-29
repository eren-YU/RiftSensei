# RiftSensei 架构与协议规范（v1.3）

本文档定义 RiftSensei 单二进制复盘引擎的内部架构、本地 HTTP / SSE API 契约、LCU / SGP 集群发现与 `.rofl` 原生解析、官方 3D 回放导播与跟随协议、5 网关流式 BYOK 工具调用、桌面运行时行为与双重零封安全模型。

---

## 1. 单二进制架构

RiftSensei 由纯 Go 标准库（`CGO_ENABLED=0`）后端与通过 `embed.FS` 内嵌的 React 19 + Vite 前端（`internal/webui/dist/`）组成，编译为单个无外部运行依赖的可执行文件。服务默认仅绑定回环地址 `127.0.0.1:18765`（端口占用时自动递增至 `18800`）。

另支持以 `VITE_STATIC_DEMO=true` 构建纯静态演示版（`dist-pages/`），通过 `web/src/state/staticDemoAdapter.ts` 直接加载内置 `demoMatches.json`，无需本地后端即可运行于 GitHub Pages，并支持浏览器直连 BYOK（密钥仅保存于 `localStorage`，支持一键清空，覆盖 Gemini、OpenAI、DeepSeek、浏览器直连 Anthropic 与开启 CORS 的本地 Ollama）。

```mermaid
flowchart LR
  UI["内嵌 Linear 工作室\nReact 19 + Canvas (embed.FS)"]
  HTTP["Go 本地 HTTP / SSE 引擎\n127.0.0.1:18765 (/api/*)"]
  DESK["桌面单实例与托盘\ninternal/desktop"]
  LCU["只读 LCU / SGP 与热监听\ninternal/riotclient"]
  GD["离线元数据库与动态同步\ninternal/gamedata"]
  DIR["官方 3D 回放导播与跟随\ninternal/director"]
  PIV["胜率与拐点引擎\ninternal/pivots"]
  SBX["S16 沙盒与资源缓存\ninternal/sandbox · assets"]
  BYOK["5 网关流式 BYOK 与解帧\ninternal/byok · store"]
  LOL["League 客户端\nLCU / Replay API :2999"]
  SGP["腾讯 / Riot SGP 集群\n严格 TLS HTTPS"]
  LLM["用户自备 LLM 端点\nGemini / Claude / OpenAI / DeepSeek / Ollama"]

  DESK --> HTTP
  UI <--> HTTP
  HTTP --> LCU
  HTTP --> DIR
  HTTP --> PIV
  HTTP --> SBX
  HTTP --> BYOK
  LCU --> GD
  SBX --> GD
  LCU --> LOL
  LCU --> SGP
  DIR --> LOL
  BYOK --> LLM
```

### 包边界

| 目录 | 职责 |
| --- | --- |
| `internal/contracts` | 前后端共享的规范 JSON / SSE 数据契约（camelCase） |
| `internal/gamedata` | 离线内置 170+ 英雄、180–200+ S16 装备元数据、合成路径递归消解（`ResolveInventoryAtTime`）、召唤师技能 / 基石符文 / 饰品与段位中文映射（`summoners_runes.go`）及 LCU 运行时动态同步 |
| `internal/riotclient` | 跨平台 LCU 发现（Windows 零黑框 `CreateToolhelp32Snapshot` + PID 缓存单次 CIM）、10 国服 + 16 外服 SGP 映射、后台热监听（`Watcher`）、首次连接战绩同步、独立只读召唤师侦察（`scout.go`）、事件锚定轨迹与眼位生命周期重建（`WARD_PLACED` + `WARD_KILL` 截断）、纯标准库 `.rofl` 解析器（`rofl.go`）与 10s 线性插值归一化 |
| `internal/director` | 官方 `127.0.0.1:2999` Replay API 控制器、异步拉起等待（`SeekAsync`）、`250ms` 实时跟随（`StartLiveFollow`）、等距镜头映射与 `Config/game.cfg` 安全读写 |
| `internal/pivots` | Logistic 胜率曲线 `wpPct`（`3.0..97.0`）、Top-3 间隔 `>= 60s` 拐点检测与确定性反事实推演双曲线（`counterfactual.go`） |
| `internal/sandbox` | 离线 5 场 S16（26.24）10s 采样物理沙盒对局（含全员技能/符文/伤转/眼位）及静态演示导出（`DumpSandboxJSON`） |
| `internal/assets` | 英雄、装备与峡谷小地图纹理本地缓存（`~/.riftsensei/assets-cache/`）及 `200 OK` SVG 离线兜底 |
| `internal/store` | `~/.riftsensei/` 原子持久化（`config.json`、`preferences.json`、`rules.json`、`audits.json`、`matches/*.json`）与 `.env` 环境变量凭证自动发现 |
| `internal/byok` | 5 网关统一流式 Tool Calling 循环（6 项工具）、模型别名归一化、思考链透传、规则提纯、纯语义审片（`RunSemanticAuditWithPrefs`）与单帧诊断（`AnalyzeFrameWithPrefs`） |
| `internal/desktop` | 跨平台单实例唤醒探测（校验 `appSignature == "riftsensei"`）、隐藏子进程与原生 `ShellExecuteW` 浏览器唤起（`proc_windows.go`）、零 CGO 纯 Win32 系统托盘（`tray_windows.go`）与开机静默自启（`autostart_windows.go`） |
| `packaging/windows` | 纯 Go 标准库生成多分辨率 `.ico` 与 DPI 感知 AMD64 PE/COFF `.syso` 资源（`gen_syso.go`） |
| `web` | React 19 + TypeScript + Vite 前端（`manualChunks` 分包：`vendor-react`、`vendor-icons`、`byok-engine`），构建输出至 `internal/webui/dist/` 或 `dist-pages/` |

### 本地数据目录（`~/.riftsensei/`）

| 文件 / 目录 | 权限 | 用途 |
| --- | --- | --- |
| `config.json` | `0600` | BYOK 网关配置（`provider`、`model`、`baseUrl`、`apiKey`）；API 响应仅返回脱敏 `apiKeyMasked`，传入 `"__CLEAR__"` 可一键清空密钥 |
| `preferences.json` | `0600` | 5 标签页设置中心偏好（`AppPreferences`：舞台/导播默认值、客户端路径、`historySyncLimit`、`showSandboxMatches`、`autoPostGameAudit`、`mainRole`、`coachNote`、`maxArchivedMatches`、`openBrowserOnLaunch`、`launchAtLogin`） |
| `rules.json` | `0644` | 用户自然语言战术信条列表（首次启动预置 6 条可编辑 S16 信条），查询时附带近 10 场审片达标序列 |
| `audits.json` | `0644` | 按 `matchId` 索引的纯语义审片结果 `RuleAuditMark[]`（含可选 `reasoningCn`） |
| `matches/{matchId}.json` | `0644` | 实机与导入对局本地归档（默认最多保留 200 场，可通过 `maxArchivedMatches` 设为 `50` / `200` / `500`，原子写入） |
| `assets-cache/` | `0755` | CommunityDragon / DataDragon 英雄、装备与峡谷小地图纹理磁盘缓存 |

---

## 2. 本地 HTTP 与 SSE API 契约

所有接口挂载于 `http://127.0.0.1:18765/api/*`（Vite 开发态通过代理将 `/api` 转发至 `http://127.0.0.1:18765`）。JSON 字段严格对应 [types.go](../internal/contracts/types.go) 与前端 `web/src/types/contracts.ts`。

| Method | Path | 请求体 | 响应体 / 行为 |
| --- | --- | --- | --- |
| `GET` | `/api/status` | — | `EngineStatus`（连接模式、热监听、归档数、跟随状态、凭证来源、`appSignature`） |
| `GET` | `/api/events` | — | `text/event-stream` SSE 实时事件流（推送 `LiveServerEvent`） |
| `GET` | `/api/matches` | — | `MatchSummary[]`（存在实机对局时自动隐藏 5 场沙盒演示，可通过 `showSandboxMatches` 重新显示） |
| `GET` | `/api/matches/{matchId}` | — | `MatchDetail`（含 10s 采样帧、事件、眼位生命周期、Top-3 拐点与反事实分支、已保存审片标记；`.rofl` 仅元数据条目在客户端连线时按需升级为完整轨迹） |
| `GET` | `/api/scout/summoner?name=<GameName#Tag>&limit=20` | — | **独立只读**同大区召唤师侦察（返回 `SummonerScoutResponse`：段位与近期战绩列表）；LCU 离线或沙盒模式返回 HTTP `503`，**绝不写入个人归档或 `G` 进化统计** |
| `GET` | `/api/scout/matches/{matchId}?puuid=...&gameId=...` | — | **独立只读**拉取指定侦察对局详情（以目标 `puuid` 为焦点视角，`summary.source: "scout"`，含拐点与反事实曲线）；**绝不混入个人列表、归档或 `G` 进化统计** |
| `POST` | `/api/matches/sync` | — | 主动触发 LCU/SGP 战绩同步与本地 `.rofl` 目录扫描（共用 `Server.SyncNow`），重置瞬态补全失败缓存并唤醒后台补全器，返回 `SyncMatchesResponse` |
| `POST` | `/api/matches/import` | `MatchDetail`、原始 SGP/LCU JSON 或 `{ matches: [...] }` | 归一化并补充 `WP(t)` / 拐点 / 反事实分支，加载并归档，返回结果 |
| `POST` | `/api/matches/import-rofl` | 原始 `.rofl` 二进制（配 `X-Rofl-Filename`）或 `{ fileName, dataBase64 }`（上限 `80 MiB`） | 纯 Go 标准库有界解析（`< 1 MiB` 扫描窗口，提取技能/符文/饰品/输出/承伤/视野）；在线时优先升级为 SGP/LCU 完整轨迹，离线保留 `roflMetadataOnly: true` 战绩与双端点边界帧 |
| `GET` | `/api/evolution` | — | `EvolutionSummary`（多场死亡热力点、高未花金币阵亡、按时间排列的 `GD@14` 趋势、信条违背榜、`unauditedMatchIds` 待回溯清单与零 Token 确定性 `practiceBrief` 刻意练习课题） |
| `POST` | `/api/matches/{matchId}/semantic-audit` | — | 调用用户 BYOK 网关执行纯语义审片（`MaxTokens: 4096`，注入可选 `mainRole` 与 `coachNote`），保存并返回 `RuleAuditMark[]`；未配置（除 Ollama）返回 HTTP `400` |
| `POST` | `/api/matches/{matchId}/ai-frame` | `FrameAnalysisRequest` | 截取 `±20s` 10 人位置/装备/事件上下文，调用 BYOK（`JSONMode: true`，注入可选 `mainRole` 与 `coachNote`）返回 `FrameAnalysisResponse` |
| `POST` | `/api/director/seek` | `DirectorCommand` | 调度 Replay API、`SeekAsync`（下载 `.rofl` 并轮询等待；LCU 不可用时支持 Windows 直启本地 `.rofl`）或沙盒模拟，返回 `DirectorResponse` |
| `POST` | `/api/director/enable-cfg` | `{ enabled?: boolean }`（可选，默认 `true`） | 检测并幂等写入 `EnableReplayApi=1` 或 `EnableReplayApi=0`（无 `game.cfg` 时切换沙盒内存态），返回更新后的 `EngineStatus`（含 `ok`、`messageCn`） |
| `POST` | `/api/director/follow` | `{ enabled?: boolean }` | 开启 / 关闭 3D 回放进度实时跟随（`250ms` 轮询 `:2999/replay/playback`） |
| `GET` | `/api/rules` | — | `TacticalRule[]`（含 `recentOutcomes`、`recentPassCount`、`recentTotalCount`） |
| `POST` | `/api/rules` | `TacticalRule` | 新增或更新战术信条，返回 `TacticalRule` |
| `POST` | `/api/rules/import` | `RulesImportRequest` 或 `TacticalRule[]` | 批量导入备份信条 JSON（`replace: false` 合并或 `replace: true` 覆盖），返回更新后的 `TacticalRule[]` |
| `DELETE` | `/api/rules/{id}` | — | 删除指定信条 |
| `POST` | `/api/rules/distill` | `DistillRequest` | 从笔记/字幕提纯 `1–5` 条 `TacticalRule[]`（通过用户 BYOK 网关）并持久化 |
| `GET` | `/api/preferences` | — | `AppPreferences`（Windows 下同步读取注册表 `launchAtLogin` 实际状态） |
| `POST` | `/api/preferences` | `AppPreferences` | 校验并 `0600` 原子写入 `preferences.json`，同步 Win32 自启项、重扫回放目录并广播 `matches_synced` |
| `GET` | `/api/storage/stats` | — | `StorageStats`（数据目录、归档场次与字节数、缓存文件数与字节数、审片数、信条数、自动探测的 `game.cfg` 与 `Replays` 目录及自启支持状态） |
| `POST` | `/api/storage/clear` | `StorageClearRequest` | 清理 `assets_cache` \| `audits` \| `archived_matches`（清理归档时保留 5 场内置沙盒维持舞台可用），返回 `StorageClearResponse` |
| `GET` | `/api/config` | — | `ByokConfig`（含 `apiKeyMasked` 与 `hasApiKey`，绝不返回明文密钥） |
| `POST` | `/api/config` | `ByokConfigInput` | 保存配置（`0600` 原子写入；`apiKey: "__CLEAR__"` 一键清空密钥），返回脱敏 `ByokConfig` |
| `POST` | `/api/byok/test` | `ByokConfigInput`（可选） | 真实连通性探测（同 provider 未填字段继承已保存值，绝不回落泄漏密钥），返回 `ByokTestResponse` |
| `POST` | `/api/chat` | `ChatRequest` | 非流式多轮工具调用对话（最多 4 轮），返回 `ChatTurnResponse` |
| `POST` | `/api/chat/stream` | `ChatRequest` | `text/event-stream` SSE 流式工具调用对话，逐帧推送 `ChatStreamEvent`（前端异常时自动回退 `/api/chat`） |
| `GET` | `/api/assets/champion/{key}.png` | — | 本地缓存 → CDragon / 动态 DDragon 版本 → 离线 `200 OK` `image/svg+xml` 几何兜底 |
| `GET` | `/api/assets/item/{itemId}.png` | — | 同上，永不返回 `404` 破图 |
| `GET` | `/api/assets/map/rift.png` | — | 缓存官方 CommunityDragon 2D 召唤师峡谷底图纹理 → 离线 `200 OK` 深黑 SVG 兜底 |
| `POST` | `/api/admin/shutdown` | — | 仅限回环调用，触发后台无窗口服务优雅退出 |

未匹配的 `/api/*` 路径返回 JSON `404`；非 `/api/` 未知路径回退至 `index.html`（SPA 路由）。启动参数（[main.go](../cmd/riftsensei/main.go)）：`--port`（默认 `18765`，占用时自动在 `127.0.0.1` 上递增至 `18800`）、`--no-open`（禁用自动打开浏览器）、`--no-wake`（禁用探测并唤醒已有运行实例）、`--data-dir`（覆盖 `~/.riftsensei`）、`--sandbox`（强制沙盒演示模式）、`--console`（保留精简控制台启动诊断信息）。

### 核心数据结构摘要

```ts
EngineStatus {
  mode: string;                  // "sandbox" | "live"
  lcuConnected: boolean;
  sgpServerId: string;
  summonerName: string;
  replayApiReady: boolean;
  replayCfgEnabled: boolean;
  byokConfigured: boolean;
  activeProvider: string;
  activeModel: string;
  lcuWatcherActive?: boolean;
  archivedMatchCount?: number;
  directorFollow?: boolean;
  credentialSource?: "config" | "env" | "none";
  appSignature?: "riftsensei";
  realMatchCount?: number;
  showingSandbox?: boolean;
  hydratingCount?: number;
  appVersion?: string;
}

MatchSummary {
  // ...核心字段见 types.go
  source?: "sandbox" | "live" | "rofl" | "import" | "scout";
  roflMetadataOnly?: boolean;    // 离线 .rofl 仅载入战绩与边界帧，无 10s 空间轨迹
  roflPath?: string;
}

ParticipantInfo {
  // ...基础信息与 itemEvents 见 types.go
  spell1Id?: number; spell2Id?: number;
  spell1NameCn?: string; spell2NameCn?: string;
  keystoneId?: number; keystoneNameCn?: string;
  trinketItemId?: number; trinketNameCn?: string; // 第 7 格饰品槽位
  damageDealt?: number;
  damageSharePct?: number;       // 队内伤害占比 %
  damagePerGoldPct?: number;     // 伤转率 = damageDealt / max(1, finalGold) * 100
  damageTaken?: number;
  visionScore?: number;
  finalGold?: number;
}

MatchEvent {
  // ...基础坐标与事件字段见 types.go
  wardType?: "YELLOW_TRINKET" | "CONTROL_WARD" | "SIGHT_WARD" | "BLUE_TRINKET";
  expiresAtSec?: number;         // 由 WARD_KILL 提前截断以还原真实视野消失时刻
  visionRadius?: number;         // 蓝饰品 500，其余眼位 900
}

CounterfactualPoint { timestampSec: number; wpPct: number; }
CounterfactualBranch {
  titleCn: string; summaryCn: string;
  actualWpAfter: number; optimalWpAfter: number;
  recoveredWp: number; goldSwing60s: number;
  samples: CounterfactualPoint[]; // [t-10s..t+90s] 10s 步长，从 t-10s 真实 WP 分叉
}

PivotPoint {
  // ...rank / timestampSec / deltaWp / headlineCn / vectors 等见 types.go
  counterfactual?: CounterfactualBranch;
}

DeliberatePracticeBrief {
  headlineCn: string; actionCn: string; evidenceCn: string;
  focusScope: string; severity: "high" | "medium" | "calm";
}

SummonerRankedEntry {
  queueType: string; queueLabelCn: string;
  tier: string; tierCn: string; division?: string;
  leaguePoints: number; wins: number; losses: number; winRatePct: number;
}

SummonerScoutResponse {
  puuid: string; summonerName: string; summonerLevel: number;
  profileIconId: number; sgpServerId: string;
  ranked: SummonerRankedEntry[];
  matches: MatchSummary[];       // source: "scout"，与个人归档完全隔离
}

AppPreferences {
  defaultTerrainMode: "terrain" | "wireframe";
  defaultPreRollSec: number;     // 3 | 5 | 8 (默认 5)
  defaultReplaySpeed: number;    // 0.25 | 0.5 | 1.0 (默认 0.5)
  unspentGoldAlert: number;      // 1000 | 1200 | 1500 (默认 1200)
  autoFocusNewMatch: boolean;
  showSandboxMatches: boolean;   // 有实机对局后是否仍显示 5 场沙盒
  leagueInstallDir: string;
  gameCfgPath: string;
  replayFolderDir: string;
  historySyncLimit: number;      // 10 | 20 | 50 (默认 20)
  autoPostGameAudit: boolean;    // 默认 false
  mainRole: "" | "TOP" | "JUNGLE" | "MIDDLE" | "BOTTOM" | "UTILITY";
  coachNote: string;             // <= 200 字，注入 AI 提示词
  maxArchivedMatches: number;    // 50 | 200 | 500 (默认 200)
  openBrowserOnLaunch: boolean;  // 默认 true
  launchAtLogin: boolean;        // Windows 注册表静默自启
}

SyncMatchesResponse {
  ok: boolean; syncedCount: number; roflScannedCount: number;
  totalMatches: number; messageCn: string; matches: MatchSummary[];
}

StorageStats {
  dataDir: string; archivedMatchCount: number; maxArchivedMatches: number;
  archivedMatchesBytes: number; assetsCacheBytes: number; assetsCacheFiles: number;
  auditMatchCount: number; rulesCount: number;
  detectedGameCfgPath?: string; detectedReplayDirs?: string[];
  listenAddr?: string; appVersion?: string; osArch?: string;
  launchAtLoginSupported: boolean; launchAtLoginEnabled: boolean;
}

EvolutionSummary {
  sourceMode: "live" | "sandbox";
  totalMatches: number; hydratedMatches: number; pendingHydrationCount: number;
  unauditedMatchIds: string[];   // 按最新优先排序，供确认后批量补审
  unspentGoldThreshold: number;
  deaths: EvolutionDeathPoint[];
  trends: EvolutionMatchTrend[];
  ruleStats: EvolutionRuleStat[];
  practiceBrief?: DeliberatePracticeBrief; // 零 Token 确定性「下局唯一刻意练习课题」
}

TacticalRule {
  id: string; title: string; content: string; scope: string;
  enabled: boolean; createdAt: string;
  recentPassCount?: number;
  recentTotalCount?: number;
  recentOutcomes?: boolean[];    // 最近 10 场审片达标序列
}

RuleAuditMark {
  ruleId: string; ruleTitle: string; passed: boolean;
  timestampSec: number; verdictCn: string;
  reasoningCn?: string;          // 可选思考链摘要
  vectors?: TacticalVector[];
}

FrameAnalysisRequest {
  matchId: string;
  timestampSec: number;
  pivotRank?: number;
}
FrameAnalysisResponse {
  timestampSec: number;
  headlineCn: string;            // <= 26 汉字
  analysisCn: string;
  reasoningCn: string;
  vectors: TacticalVector[];
  model: string;
  latencyMs: number;
}

ChatStreamEvent {
  type: "thinking" | "tool_call" | "tool_result" | "client_action" | "delta" | "done" | "error";
  text?: string;
  toolName?: string;
  clientAction?: ClientAction;
  replyMarkdown?: string;
  toolCallsExecuted?: string[];
  directorResult?: DirectorResponse;
}

LiveServerEvent {
  type: "status" | "match_added" | "matches_synced" | "director_progress" | "director_playhead" | "audit_done";
  status?: EngineStatus;
  match?: MatchSummary;
  matches?: MatchSummary[];
  messageCn?: string;
  progressPct?: number;
  playheadSec?: number;
  playing?: boolean;
  speed?: number;
}

ClientAction {
  type: "SEEK_TIMELINE" | "DRAW_VECTORS" | "RULE_SAVED";
  timestampSec?: number; speed?: number;
  vectors?: TacticalVector[]; captionCn?: string;
}
```

其余契约（`MatchDetail`、`ItemEvent`、`TimelineSample`、`ParticipantSample`、`TacticalVector`、`DirectorCommand`、`DirectorResponse`、`ByokConfig`、`ByokConfigInput`、`ByokTestResponse`、`ChatMessage`、`ChatRequest`、`ChatTurnResponse`、`DistillRequest`、`StorageClearRequest`、`StorageClearResponse`、`RulesImportRequest`、`EvolutionDeathPoint`、`EvolutionMatchTrend`、`EvolutionRuleStat`、`EvolutionViolationRef`）以 [types.go](../internal/contracts/types.go) 为唯一事实来源。

### 2.1 v1.3 空间分析、视野与侦察引擎语义

- **极简反事实推演（`PivotPoint.counterfactual`）**：零滑块预设双曲线，由 `internal/pivots/counterfactual.go` 基于 `wp.go` 的 `rawWinProb` 确定性生成 `[t-10s..t+90s]`（10s 步长）的「实际发生 vs 最优止损置换」对比曲线。负拐点模拟止损避战（回收约 55%–75% 胜率冲击），正拐点模拟错失机会基线对照（对比收益 45%–65%）。前端 `FinalCutTimeline` 仅在激活拐点时以翠绿虚线叠加显示，并附带 `60s` 经济 / WP 差值摘要。
- **纯盲第一视角战争迷雾（快捷键 `V`）**：严格二态切换（`全亮上帝视角 ↔ 纯盲第一视角`）。视野圆集合覆盖存活友方英雄（`1350`）、存活友方防御塔（`1100`）、己方基地泉水（`2100`）与有效友方眼位（蓝饰品 `500`，其余 `900`；由 `WARD_PLACED` 写入生命周期并结合 `WARD_KILL` 截断 `expiresAtSec`）。视野外敌方英雄完全隐藏（不渲染头像、血条与实时尾迹），并回溯最多 `45s` 绘制克制的 `最后露头 · Xs前` 虚线标记。
- **10 人全量出装、伤转指标与英雄对位微图**：`ParticipantInfo` 补齐双召唤师技能、基石符文、第 7 格饰品槽、输出与队内占比、伤转率（`damageDealt / max(1, finalGold) * 100`）、承伤与视野分；`Tab` 浮层支持双模式切换（`实时快照 | 伤转与视野`）。2D 舞台内嵌可折叠双英雄对位微图（Matchup Micro-Chart），对比焦点英雄与同路对手（或任意点击选中的英雄）的实时 `Δ经济`、`Δ等级`、`Δ补刀` 与全场经济差曲线。
- **静态刻意练习课题（`G` 进化画像）**：零 Token 确定性诊断卡 `practiceBrief` 固定展示于 `G` 视图右上角顶部（按高未花金币阵亡占比 `>= 30%` → 榜首违背信条 → 死亡时段集中度 → 平稳巩固四级优先级生成），支持一键存入战术信条，无弹窗、无托盘通知。
- **独立只读召唤师侦察（快捷键 `S`）**：经 `/api/scout/summoner`（`alias/lookup` 优先，回退 `summoners?name=`）与 `/api/scout/matches/{matchId}` 只读查询同大区目标玩家战绩并临时载入舞台（标记 `source: "scout"`），严禁写入 `s.matches`、`s.summaries` 或磁盘归档，确保个人战绩库与 `G` 进化画像零污染。

---

## 3. LCU / SGP 发现、热监听与官方 3D 回放协议

### 3.1 跨平台 LCU 发现与后台热监听

`internal/riotclient` 通过纯只读方式发现本地 League 客户端认证参数（`port`、`token`、`protocol`）：

1. **Lockfile 解析**：读取默认安装路径下的 `lockfile`，按 `process:pid:port:token:protocol` 格式提取本地回环端口与 Basic 认证密码（用户名固定为 `riot`）。
2. **Windows 零黑框进程发现（`discovery_windows.go`）**：当无 `lockfile` 或权限受限时，先通过纯 Win32 `CreateToolhelp32Snapshot(0x00000002, 0)` / `Process32FirstW` / `Process32NextW` 扫描 `LeagueClientUx.exe`（**零 `OpenProcess`**）；客户端未运行时立即返回 `ErrLCUNotFound`（**零 PowerShell 轮询**）；仅在首次发现新 PID 时执行**一次** PID 缓存的 CIM 命令行读取，且所有子进程强制注入 `HideWindow: true` 与 `CreationFlags: 0x08000000`（`CREATE_NO_WINDOW`）。连接后通过 `LCUAuth.RootInstallDir()` 自动从 `LeagueClient` 子目录推导 WeGame 安装根目录，同步更新 `game.cfg` 与 `Replays` 探测路径（`Server.SetDetectedInstallDir`）。
3. **后台热监听（`Watcher`）**：每 `3s` 轮询客户端状态——支持先开工作台后开客户端的自动挂载，客户端关闭时干净断开；处于 `InProgress` 对局中时静默休眠（零对局内干扰），并在 `EndOfGame` 后 `3s` 内自动拉取新战绩并经 `/api/events` 推送 `match_added`（若用户开启 `autoPostGameAudit` 且已配置 BYOK 与启用信条，后台自动触发纯语义审片并推送 `audit_done`）。
4. **首次连接历史同步与后台节流补全（`internal/server/sync.go`）**：客户端首次连接时按 `historySyncLimit`（`10` / `20` / `50`，默认 `20`）通过 `OnInitialMatches` 与 `RegisterSummaries` 注册最近对局摘要，存在任意实机对局后自动隐藏 5 场内置沙盒（可在设置中开启 `showSandboxMatches` 恢复显示）；后台补全 worker 以 `1.5s` 间隔逐场拉取完整 10s 空间轨迹并归档，对局 `InProgress` 期间自动暂停。
5. **纯标准库 `.rofl` 原生解析与本地发现（`internal/riotclient/rofl.go`）**：仅校验 `RIOT` 魔数并对文件头/尾各执行最高 `512 KiB` 有界扫描（`< 1 MiB` 内存占用，即使面对 60 MB 回放文件），兼容 ROFL v1 头部元数据偏移与 ROFL2 JSON 扫描。启动与同步时自动扫描系统与自定义 `Replays` 目录；支持窗口拖拽上传（`POST /api/matches/import-rofl`）。LCU/SGP 在线时优先升级为完整 10s 空间轨迹，离线时优雅降级为 `roflMetadataOnly: true`（保留战绩、装备与双端点边界帧），且在 Windows 下 LCU 不可用时支持直启 `League of Legends.exe <roflPath> -UseRads` 回放。

### 3.2 只读数据、元数据同步与回放端点

| 用途 | 目标 | 端点 |
| --- | --- | --- |
| 当前召唤师 | LCU | `GET /lol-summoner/v1/current-summoner` |
| 英雄 / 装备动态元数据 | LCU | `GET /lol-game-data/assets/v1/champion-summary.json`、`items.json` |
| SGP 鉴权令牌 | LCU | `GET /entitlements/v1/token`、`GET /lol-league-session/v1/league-session-token` |
| 历史摘要 / 详情（优先） | SGP | `/match-history-query/v1/products/lol/player/{puuid}/SUMMARY`、`DETAILS` |
| 历史回退（兜底） | LCU | `/lol-match-history/v1/products/lol/current-summoner/matches`、`/games/{id}`、`/game-timelines/{id}` |
| `.rofl` 回放下载 / 启动 / 元数据 | LCU | `POST /lol-replays/v1/rofls/{gameId}/download`、`POST /lol-replays/v1/rofls/{gameId}/watch`、`GET /lol-replays/v1/metadata/{gameId}` |

- **TLS 校验边界**：仅对 `127.0.0.1` 本地回环（LCU 与 `:2999` Replay API）允许自签名证书；所有远程 SGP 与 BYOK HTTPS 请求均强制执行标准 TLS 证书校验。
- **事件锚定轨迹与 10s 归一化**：`NormalizeSGPOrLCU` 与 `trajectory.go` 结合 `internal/gamedata`（170+ 英雄与 180–200+ 装备合成配方），将原生 1 分钟帧与空间事件坐标（击杀、助攻、插眼、史诗野怪、推塔、回城）锚定插值为每 `10s` 一个 `TimelineSample`，并避开野区墙体直穿，提供真实连贯的走位与历史背包状态。

### 3.3 腾讯国服 10 个 SGP 集群与外服映射

`GetSgpServerId(region, rsoPlatform)` 对齐 LeagueAkari 命名规范，覆盖腾讯国服 10 个集群与 16 个全球大区：

| 类型 | 集群 ID | 中文区名 | SGP HTTPS 端点 |
| --- | --- | --- | --- |
| 国服 | `TENCENT_HN1` | 艾欧尼亚 (电信一) | `https://hn1-k8s-sgp.lol.qq.com:21019` |
| 国服 | `TENCENT_HN10` | 黑色玫瑰 (电信十) | `https://hn10-k8s-sgp.lol.qq.com:21019` |
| 国服 | `TENCENT_TJ100` | 联盟四区 (TJ100) | `https://tj100-sgp.lol.qq.com:21019` |
| 国服 | `TENCENT_TJ101` | 联盟五区 (TJ101) | `https://tj101-sgp.lol.qq.com:21019` |
| 国服 | `TENCENT_NJ100` | 联盟一区 (NJ100) | `https://nj100-sgp.lol.qq.com:21019` |
| 国服 | `TENCENT_GZ100` | 联盟二区 (GZ100) | `https://gz100-sgp.lol.qq.com:21019` |
| 国服 | `TENCENT_CQ100` | 联盟三区 (CQ100) | `https://cq100-sgp.lol.qq.com:21019` |
| 国服 | `TENCENT_BGP2` | 峡谷之巅 (BGP2) | `https://bgp2-k8s-sgp.lol.qq.com:21019` |
| 国服 | `TENCENT_PBE` | 国服体验服 (PBE) | `https://pbe-sgp.lol.qq.com:21019` |
| 国服 | `TENCENT_PREPBE` | 国服预体验服 (PREPBE) | `https://prepbe-sgp.lol.qq.com:21019` |

其余 16 个外服大区（`KR`、`EUW`、`NA1`、`JP`、`TW2`、`SG2`、`PH2`、`VN2`、`TH2`、`BR1`、`OC1`、`TR1`、`LA1`、`LA2`、`RU`、`PBE`，端点形如 `https://<id>-red.lol.sgp.pvp.net`）同样定义于 [sgp_servers.go](../internal/riotclient/sgp_servers.go)。

### 3.4 官方 Riot Replay API（`127.0.0.1:2999`）、异步拉起与实时跟随

`internal/director` 仅调用官方本地回放接口 `https://127.0.0.1:2999/replay/*`：

| 端点 | 方法 | 作用与载荷 |
| --- | --- | --- |
| `/replay/game` | `GET` | 探测当前是否处于 `.rofl` 3D 回放会话 |
| `/replay/playback` | `GET` / `POST` | 读取或设置 `{time, speed, paused, seeking}`；跳转时刻为 `max(0, timestampSec - preRollSec)`，`speed` 钳制于 `[0.25, 2.0]` |
| `/replay/render` | `GET` / `POST` | 读取或设置 `{cameraMode, cameraPosition: {x, y, z}, cameraRotation, selectionName, interfaceScore}` |

**召唤师峡谷坐标映射**：`MapRiftToCamera(x, y)` 将 2D 平面坐标（`0..15000, 0..15000`）按等距俯仰角转换为 Riot 3D 摄像机水平坐标（详见 [director.go](../internal/director/director.go)）：

```text
DefaultCameraHeight   = 2250.0
DefaultGroundHeight   = 50.0
DefaultCameraPitchDeg = 56.0
DefaultCameraYawDeg   = 0.0

isoOffsetZ = (2250.0 - 50.0) / tan(56° * π / 180)
camX       = clamp(x, 0, 15000)
camZ       = clamp(y - isoOffsetZ, -1800, 15000)

renderPayload = {
  cameraMode: "top",
  cameraPosition: { x: camX, y: 2250.0, z: camZ },
  cameraRotation: { x: 0.0, y: 56.0, z: 0.0 },
  selectionName:  resolvedSelectionName,
  interfaceScore: true
}
```

回放客户端的 `DialContext` 硬编码仅放行 `127.0.0.1:2999` 并禁用重定向，确保自签名 TLS 豁免绝不会泄漏至任何外部主机。

**异步导播与实时跟随**：

- **`SeekAsync`**：若 `:2999` 已就绪则立即跳转（`live_3d`）；否则先触发 `EnsureReplayDownloaded`（检查元数据 → 按需下载 `.rofl` → 经 SSE 推送 `director_progress` 百分比 → 启动 3D 客户端），随后最多轮询 `:2999/replay/playback` `35s`，就绪后立即执行预滚定位与镜头切换。无客户端时降级返回 `sandbox_sim`。
- **`StartLiveFollow`**：开启 `POST /api/director/follow` 且 `:2999` 在线时，每 `250ms` 轮询 `GET /replay/playback` 并通过 `/api/events` 推送 `director_playhead`（`playheadSec`、`playing`、`speed`），让 2D 空间时间轴与 3D 客户端进度双向同步。

### 3.5 `EnableReplayApi=1/0` 双向配置

Riot 回放接口要求 `Config/game.cfg` 中存在 `[General] -> EnableReplayApi=1`。[gamecfg.go](../internal/director/gamecfg.go) 自动扫描 Windows（Riot 与各盘符 Tencent / WeGame 路径）及 macOS 默认安装位置（支持通过 `AppPreferences.gameCfgPath` / `leagueInstallDir` 覆盖），通过 `POST /api/director/enable-cfg`（`{ enabled?: boolean }`）双向切换 `1` / `0`，仅在需变更时写入 `.bak` 备份并通过临时文件原子替换（完整保留 CRLF / LF 与其余配置段）；未找到文件时切换安全的内存沙盒标志位。

---

## 4. 通用 5 网关流式 BYOK Tool Calling 协议

`internal/byok` 直接通过 Go 标准库 `net/http` 访问用户自备密钥（或本地 Ollama / OpenAI 兼容网关）的模型接口，不经由任何第三方中转服务器。

### 支持的 5 个网关

| Provider ID | 协议路径 | 鉴权方式 | Tool Schema | 默认 Base URL | 默认 Model（设置面板参考） |
| --- | --- | --- | --- | --- | --- |
| `gemini` | `v1beta/models/{model}:generateContent` | `x-goog-api-key` | `functionDeclarations` / `functionCall` / `functionResponse` | `https://generativelanguage.googleapis.com` | `gemini-helium` |
| `anthropic` | `/v1/messages` | `x-api-key` + `anthropic-version: 2023-06-01` | `tools` / `tool_use` / `tool_result` | `https://api.anthropic.com` | `claude-sonnet-4-20250514` |
| `openai` | `/v1/chat/completions` | `Authorization: Bearer <key>` | OpenAI `tools` | `https://api.openai.com` | `gpt-4o` |
| `deepseek` | `/v1/chat/completions` | `Authorization: Bearer <key>` | OpenAI 兼容 `tools` | `https://api.deepseek.com` | `deepseek-chat` |
| `ollama` | `/v1/chat/completions` | 无需 API Key | OpenAI 兼容 `tools` | `http://127.0.0.1:11434` | `qwen2.5:14b` |

### 凭证优先级与本地 `.env` 自动发现

`internal/store/envloader.go` 按以下原则安全解析运行时凭证（绝不打印或返回明文密钥）：

1. 优先使用 `~/.riftsensei/config.json` 中已保存的密钥（`credentialSource: "config"`）。
2. 当 `config.json` 未配置密钥时，自动探测进程环境变量与本地未追踪环境文件（`./personal-credentials.env`、`./.env`、`~/.riftsensei/.env`）中的标准变量（`RIFTSENSEI_API_KEY`、`DEEPSEEK_API_KEY`、`OPENAI_API_KEY`、`GEMINI_API_KEY`、`ANTHROPIC_AUTH_TOKEN`、`ANTHROPIC_API_KEY` 及对应 `*_BASE_URL`、`RIFTSENSEI_MODEL`），命中时标记 `credentialSource: "env"`。
3. 均未命中时标记 `credentialSource: "none"`；所有 HTTP 接口（包括 `GET /api/config`）始终仅输出脱敏值 `apiKeyMasked`。
4. **推理模型兼容**：`TestConnection` 使用 `MaxTokens: 256` 并在返回非空 `Text` 或 `Reasoning` 时判定 `ok: true`；对话、审片、提纯与单帧诊断使用 `MaxTokens: 4096`，避免思考链耗尽正文预算。常见带空格/漏连字符的 DeepSeek 型号写法会被自动归一化。

### 流式工具调用循环（最多 4 轮）

`POST /api/chat/stream`（`RunChatTurnStream`）在 OpenAI / DeepSeek / Ollama 上启用真实 `stream: true` SSE（Gemini / Anthropic 提供分片回退），按序实时输出：

1. `thinking`：透传 `delta.reasoning_content` 至前端可折叠思考链面板。
2. `tool_call` / `tool_result`：实时回显工具执行状态。
3. `client_action`：工具产生副效应时立即下发至前端画布（无需等待整轮文本结束）。
4. `delta`：逐 token 流式渲染正文。
5. `done` / `error`：收敛本轮 `replyMarkdown`、`toolCallsExecuted` 与可选 `directorResult`。

| 工具名 | 参数 | 行为与前端副效应 |
| --- | --- | --- |
| `inspect_timeline_window` | `matchId`, `startSec`, `endSec` | 返回时间窗内压缩后的英雄坐标、未花金币、经济差与事件 |
| `seek_replay_director` | `matchId`, `timestampSec`, `speed`, `labelCn` | 调用本地 `Director` 跳转并下发 `ClientAction{type: "SEEK_TIMELINE"}` |
| `list_tactical_rules` | — | 读取用户当前生效的自然语言战术信条 |
| `save_tactical_rule` | `title`, `content`, `scope` | 写入 `rules.json` 并下发 `ClientAction{type: "RULE_SAVED"}` |
| `get_pool_summary` | — | 汇总当前已加载对局的胜负与英雄池统计 |
| `draw_tactical_vectors` | `vectors`（1–3 条，`0..15000` 坐标与 `optimal`/`actual` 类型）, `captionCn` | 下发 `ClientAction{type: "DRAW_VECTORS"}`，直接在 2D 召唤师峡谷舞台绘制战术走位箭头 |

### 信条提纯、纯语义审片、AI 解帧与个人档案注入

- **字幕 / 笔记提纯**：`DistillRulesFromText` 将 B 站字幕或复盘笔记提纯为 `1–5` 条结构化 `TacticalRule`。
- **纯语义审片**：`RunSemanticAuditWithPrefs` 将压缩时间轴、回城/未花金币窗口、事件、阵亡与拐点连同启用信条一并交由用户 BYOK 模型输出严格 JSON `RuleAuditMark[]`（`verdictCn <= 26` 字，附可选 `reasoningCn`）。不存在硬编码 `if-else` 伪装的 AI 结论；未配置密钥（除 Ollama）时返回 `ErrBYOKNotConfigured`（HTTP `400`）。
- **AI 单帧诊断**：`AnalyzeFrameWithPrefs`（快捷键 `F`）抽取当前时刻前后 `±20s` 的 10 人坐标、经济、未花金币、装备与附近事件，强制 `JSONMode: true` 返回 `headlineCn`（`<= 26` 字）、两句精炼 `analysisCn`、`reasoningCn` 与 `1–2` 条矢量轨迹直接绘于地图之上。
- **个人偏好注入**：当 `AppPreferences` 设置了 `mainRole` 或 `coachNote`（`<= 200` 字）时，对话、审片与解帧系统提示词自动附带玩家主玩位置与自定义教练备注。
- **未配置降级**：未配置 BYOK 时，`POST /api/chat` 仍可识别直接时间戳跳转（如 `[28:40]`），其余请求返回简洁的 `⌘,` 配置引导。

---

## 5. 桌面运行时行为

- **单实例唤醒（`internal/desktop/singleinstance.go`）**：启动时快速探测 `127.0.0.1` 端口范围内的 `/api/status`，仅当响应校验通过 `appSignature == "riftsensei"`（或匹配的模式/集群字段）时打开已有工作台标签页并退出新进程，避免重复常驻后台进程。
- **Windows 无黑框托盘、原生浏览器唤起与静默开机自启（`proc_windows.go`、`tray_windows.go`、`autostart_windows.go`）**：发布包以 `CGO_ENABLED=0` + `-H=windowsgui` 编译，内嵌 `packaging/windows/gen_syso.go` 生成的多分辨率图标与 DPI 感知 manifest。浏览器打开通过 Win32 `shell32.dll -> ShellExecuteW` 原生调用（零 `rundll32.exe` 子进程），所有辅助 `exec.Cmd` 均经 `desktop.ConfigureHiddenCommand` 设置 `CREATE_NO_WINDOW`。系统托盘支持**左键单击即时唤醒**工作台，右键提供三项菜单（「打开 RiftSensei 工作台」/「**立即同步最新战绩**」（调用 `Server.SyncNow`）/「退出后台引擎」），配合 `POST /api/admin/shutdown` 优雅退出。启用 `launchAtLogin` 后通过零 CGO `advapi32.dll` 写入当前用户注册表 `HKCU\Software\Microsoft\Windows\CurrentVersion\Run\RiftSensei`（附加 `--no-open` 静默驻留托盘，无需 UAC 提权）；非 Windows 平台编译为安全空操作（`proc_other.go`、`tray_other.go`、`autostart_other.go`）。
- **启动打开浏览器偏好与手动版本检查**：`openBrowserOnLaunch`（默认 `true`）控制每次启动是否自动唤起默认浏览器标签页。前端通过 Vite `manualChunks` 拆分为 `vendor-react`、`vendor-icons`、`byok-engine` 控制包体体积；设置中心「系统与关于」仅在用户点击 **`检查新版本`** 时主动请求 GitHub Releases API（零自动后台联网检测）。

---

## 6. 双重零封安全模型

RiftSensei 从协议边界上切断一切触发反作弊（Vanguard / ACE）检测的风险面：

1. **赛后只读数据层（Zero Live-Game / Zero Memory）**
   - 仅访问官方客户端提供的赛后 LCU 与 SGP 只读查询接口；对局进行中（`InProgress`）后台热监听自动休眠。不读取进程内存、不拦截游戏网络包、不执行对局中实时辅助。
2. **官方本地回放导播层（Zero Injection / Zero Overlay）**
   - 仅通过 Riot 官方文档化的 `127.0.0.1:2999` Replay API 控制已结束对局的 `.rofl` 回放进度与镜头，开关采用标准 `Config/game.cfg` `EnableReplayApi=1` 配置项，且写入前自动生成 `.bak` 备份。
   - 不注入 DLL、不挂钩 DirectX / OpenGL / Vulkan、不在游戏窗口上绘制任何叠加层。
3. **本地隐私与密钥边界**
   - HTTP 引擎仅监听 `127.0.0.1` 回环地址，无通配 CORS，拒绝非回环 `Origin` 的变更请求（HTTP `403`），请求体经 `MaxBytesReader` 限流，不包含遥测上报。
   - `config.json` 权限为 `0600`，所有 HTTP 响应仅返回脱敏后的 `apiKeyMasked`；`.env` / `personal-credentials.env` 被 `.gitignore` 严格排除，构建产物与仓库绝不内嵌任何私钥或私有网关地址。
