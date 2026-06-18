# 方案设计文档：Desktop 定时任务系统

**版本：** v1.0
**日期：** 2026-06-20
**原则：** 最小入侵 — 仅改 desktop/，不碰 internal/，merge 冲突最小化

---

## 1. 架构理解

### 1.1 现有架构关键事实

```
Desktop App (Wails)
├── app.go: App struct (Wails-bound)
│   ├── ctx context.Context          (Wails app 生命周期)
│   ├── tabs map[string]*WorkspaceTab (所有 tab)
│   ├── mu sync.RWMutex
│   ├── goSafe(site, fn)             (crash_pending.go:60 — panic-safe goroutine)
│   └── startup(): 启动 restoreTabs, refreshBotRuntime, checkBuiltInMCPUpdates, ...
│
├── tabs.go: WorkspaceTab struct
│   ├── ID, Ctrl (*control.Controller), sink (*tabEventSink)
│   ├── model, mode, goal, toolApprovalMode, ...
│   └── tabEventSink.Emit() → runtime.EventsEmit("agent:event", wireEvent)
│
├── settings_app.go: Settings() → SettingsView, Set*(...) 方法
├── main.go: Wails Run(), Bind: []any{app}
│
└── 前端:
    ├── types.ts: SettingsTab 联合类型, SettingsView 接口
    ├── SettingsPanel.tsx: settingsTabLabel(), settingsTabMeta(), 渲染 switch-case
    ├── bridge.ts: AppBindings 接口 + dev mock
    └── locales/{en,zh,zh-TW}.ts: i18n 字符串
```

### 1.2 现有 goroutine 启动模式

```go
// app.go:startup()
a.goSafe("refreshBotRuntime", a.refreshBotRuntime)
a.goSafe("checkBuiltInMCPUpdates", a.checkBuiltInMCPUpdates)
a.goSafe("sendStartupPing", a.sendStartupPing)
a.goSafe("flushMetrics", a.flushMetrics)
a.goSafe("flushPendingCrash", a.flushPendingCrash)
```

所有后台循环都通过 `goSafe` 启动，带 panic recovery。

### 1.3 Submit 机制

```go
// app.go:603
func (a *App) SubmitToTab(tabID, input string) {
    trimmed := strings.TrimSpace(input)
    if trimmed == "/effort" || strings.HasPrefix(trimmed, "/effort ") {
        a.runEffortCommandForTab(tabID, trimmed)
        return
    }
    if ctrl := a.ctrlByTabID(tabID); ctrl != nil {
        ctrl.SubmitDisplay(input, input)
    }
}
```

定时任务触发 = 调度器调 `a.SubmitToTab(tabID, prompt)`，效果和用户亲手打字一样。

---

## 2. 设计方案

### 2.1 数据模型

```go
// desktop/scheduler/types.go

type TaskType string
const (
    TaskInterval TaskType = "interval" // 每 N 分钟/小时
    TaskDaily    TaskType = "daily"    // 每天 HH:MM
    TaskOnce     TaskType = "once"     // 一次性（指定时间）
)

type ScheduledTask struct {
    ID        string    `json:"id"`        // uuid
    TabID     string    `json:"tabId"`     // 绑定 tab
    Name      string    `json:"name"`      // 显示名称
    Type      TaskType  `json:"type"`      // interval | daily | once
    Pattern   string    `json:"pattern"`   // "10m" | "09:00" | "2026-06-20 15:00"
    Prompt    string    `json:"prompt"`    // 自然语言任务描述
    Enabled   bool      `json:"enabled"`   // 开关
    NextRun   time.Time `json:"nextRun"`
    LastRun   *time.Time `json:"lastRun,omitempty"`
    CreatedAt time.Time `json:"createdAt"`
    UpdatedAt time.Time `json:"updatedAt"`
}
```

**Field mapping (Go struct → JSON → TS type):** 一一对应。

**Persistence:** `.reasonix/scheduled-tasks.json`（和 config.json/sessions 同级）

```json
{
  "version": 1,
  "tasks": [
    {
      "id": "a1b2c3d4...",
      "tabId": "tab_abc123",
      "name": "Code Review — remot",
      "type": "interval",
      "pattern": "10m",
      "prompt": "检查 SunNull/remot 仓库是否有 code-review 标签的新 Issue，有则全面审查并反馈",
      "enabled": true,
      "nextRun": "2026-06-20T10:15:00Z",
      "createdAt": "2026-06-20T09:00:00Z",
      "updatedAt": "2026-06-20T09:00:00Z"
    }
  ]
}
```

### 2.2 调度器引擎

```go
// desktop/scheduler/scheduler.go

type Scheduler struct {
    mu     sync.Mutex
    app    *App
    path   string  // .reasonix/scheduled-tasks.json
    tasks  []ScheduledTask
    ctx    context.Context
    cancel context.CancelFunc
}

func New(app *App) *Scheduler                // 构造
func (s *Scheduler) Start()                   // goSafe 启动，阻塞在 ticker loop
func (s *Scheduler) Stop()                    // cancel → 退出 loop
func (s *Scheduler) load() error              // 读 JSON 文件
func (s *Scheduler) save() error              // 写 JSON 文件
func (s *Scheduler) check()                   // ticker 核心：遍历 tasks，到期触发
func (s *Scheduler) computeNextRun(t *ScheduledTask)  // 计算下次执行时间
```

**Ticker loop：**

```go
func (s *Scheduler) check() {
    s.mu.Lock()
    defer s.mu.Unlock()

    now := time.Now()
    for i := range s.tasks {
        t := &s.tasks[i]
        if !t.Enabled || now.Before(t.NextRun) {
            continue
        }
        if tabID := t.TabID; tabID != "" {
            s.app.SubmitToTab(tabID, t.Prompt)
        }
        now := time.Now()
        t.LastRun = &now
        t.NextRun = s.computeNextRun(t)
    }
    s.save()
}
```

**NextRun 计算：**

| TaskType | Pattern | NextRun 计算 |
|----------|---------|-------------|
| interval | `"10m"`, `"1h"` | `now.Add(duration)` |
| daily | `"09:00"`, `"17:30"` | 今天的 HH:MM；已过则明天 |
| once | `"2026-06-20 15:04"` | 解析为 time.Time，过期后 `Enabled` 不自动变（靠 UI 或 agent 管理） |

### 2.3 与 App 的集成点

```go
// desktop/app.go — 新增字段
type App struct {
    // ...existing fields...
    scheduler *scheduler.Scheduler  // NEW
}

// desktop/app.go — startup() 新增
func (a *App) startup(ctx context.Context) {
    a.ctx = ctx
    // ...existing code...

    a.scheduler = scheduler.New(a)
    a.goSafe("scheduler", a.scheduler.Start)  // NEW — 1 行
}
```

### 2.4 Wails 绑定 API

```go
// desktop/scheduler/api.go — App 上的新方法，Wails 自动生成 JS 绑定

// GetScheduledTasks 返回指定 tab 的所有任务（含全局任务：tabID=""）
func (a *App) GetScheduledTasks(tabID string) []ScheduledTask

// AddScheduledTask 新增任务
func (a *App) AddScheduledTask(tabID string, task ScheduledTask) error

// UpdateScheduledTask 更新任务（按 ID 匹配）
func (a *App) UpdateScheduledTask(tabID string, task ScheduledTask) error

// DeleteScheduledTask 删除任务
func (a *App) DeleteScheduledTask(tabID string, taskID string) error

// ToggleScheduledTask 切换任务启用状态
func (a *App) ToggleScheduledTask(tabID string, taskID string, enabled bool) error

// GetNextRun 返回指定 tab 下一次任务触发时间（用于 UI 显示）
func (a *App) GetScheduledNextRun(tabID string) *time.Time
```

### 2.5 前端

#### 2.5.1 类型定义更新

```typescript
// types.ts — 新增
export interface ScheduledTask {
  id: string;
  tabId: string;
  name: string;
  type: "interval" | "daily" | "once";
  pattern: string;
  prompt: string;
  enabled: boolean;
  nextRun: string;  // ISO 8601
  lastRun?: string;
  createdAt: string;
  updatedAt: string;
}

// SettingsTab 新增
export type SettingsTab = "..." | "tasks";
```

#### 2.5.2 设置面板（新增页签）

在 `SettingsPanel.tsx` 中：

1. **`settingsTabLabel("tasks")`** → `"定时任务"` / `"Tasks"`
2. **`settingsTabMeta("tasks", s, t)`** → `"3 个任务 · 下次: 10:15"`
3. **新增 `ScheduledTasksPage` 组件：**
   - 不依赖 `SettingsView`（`s` 可为 null），不在 `needsSettings`（第131行）中添加 "tasks"
   - 不使用 `apply` 回调——任务操作通过专属 Wails API 直连 Scheduler

```
┌────────────────────────────────────────────┐
│  定时任务                                    │
│  ────────────────────────────────────────── │
│                                             │
│  [+ 新建任务]                                │
│                                             │
│  ┌─ Code Review — remot  ───── [开关] [✎] [✕]─┐
│  │  每 10 分钟                                  │
│  │  下次: 10:15 | 上次: 10:05 · 完成           │
│  │  检查 SunNull/remot 仓库是否有 code-review...│
│  └────────────────────────────────────────────┘
│                                             │
│  ┌─ 每日编译  ─────────────── [开关] [✎] [✕]──┐
│  │  每天 09:00                                 │
│  │  下次: 明天 09:00                           │
│  │  git pull 最新代码并编译                     │
│  └────────────────────────────────────────────┘
│                                             │
│  ┌─ 提醒提交  ─────────────── [开关] [✎] [✕]──┐
│  │  一次性 · 2026-06-20 18:00                  │
│  │  提醒我提交今天的代码                         │
│  └────────────────────────────────────────────┘
└────────────────────────────────────────────┘
```

4. **新建/编辑弹窗：**
   - 名称（文本）
   - 类型（下拉：间隔/每天/一次性）
   - 周期/时间（根据类型切换输入框格式）
   - 任务描述（多行文本 + placeholder 示例）
   - 提示文字：
     ```
     写清楚任务描述即可，Agent 会自动执行。例如：
     · 检查 SunNull/remot 仓库是否有 code-review 标签的新 Issue，有则审查
     · git pull 最新代码并编译
     · 30 分钟后提醒我交代码
     ```

#### 2.5.3 Bridge 绑定

```typescript
// bridge.ts — AppBindings 新增
export interface AppBindings {
    // ...existing...
    GetScheduledTasks(tabID: string): Promise<ScheduledTask[]>;
    AddScheduledTask(tabID: string, task: ScheduledTask): Promise<void>;
    UpdateScheduledTask(tabID: string, task: ScheduledTask): Promise<void>;
    DeleteScheduledTask(tabID: string, taskID: string): Promise<void>;
    ToggleScheduledTask(tabID: string, taskID: string, enabled: boolean): Promise<void>;
    GetScheduledNextRun(tabID: string): Promise<string | null>;
}
```

#### 2.5.4 i18n

| Key | zh | en |
|-----|----|----|
| `settings.tab.tasks` | 定时任务 | Tasks |
| `settings.tasks.list` | 任务列表 | Task List |
| `settings.tasks.add` | 新建任务 | New Task |
| `settings.tasks.edit` | 编辑任务 | Edit Task |
| `settings.tasks.name` | 名称 | Name |
| `settings.tasks.type` | 类型 | Type |
| `settings.tasks.pattern` | 周期 | Schedule |
| `settings.tasks.prompt` | 任务描述 | Task Description |
| `settings.tasks.promptHint` | 写清楚即可... | Describe what to do... |
| `settings.tasks.typeInterval` | 间隔 | Interval |
| `settings.tasks.typeDaily` | 每天 | Daily |
| `settings.tasks.typeOnce` | 一次性 | Once |
| `settings.tasks.nextRun` | 下次执行 | Next Run |
| `settings.tasks.lastRun` | 上次执行 | Last Run |
| `settings.tasks.enabled` | 启用 | Enabled |
| `settings.tasks.delete` | 删除 | Delete |
| `settings.tasks.noTasks` | 暂无定时任务 | No scheduled tasks |
| `settings.pageDesc.tasks` | 配置定时任务，自动定时向聊天框发送任务描述 | Schedule recurring tasks that automatically post prompts into the chat |

### 2.6 任务生命周期

```
创建 → [Enabled=true, 计算 NextRun]
  │
  ▼
Scheduler ticker 每 5 秒检查
  │
  ├─ now >= NextRun → SubmitToTab(tabID, prompt) → 计算下次 NextRun
  │
  ├─ 手动禁用 → [Enabled=false] → ticker 跳过
  │
  ├─ 手动编辑 → NextRun 可能重新计算（如果改了 pattern）
  │
  ├─ Tab 关闭 → 任务保留但 tabID 仍指向旧 tab
  │   (取决于需求：保留 | 自动清理 | 转移到新 tab)
  │
  └─ 手动删除 → 从 JSON 文件移除
```

**Tab 生命周期联动方案：**
- Tab 关闭时 → 保留任务（不自动删除），但 ticker 触发时 `ctrlByTabID(tabID)` 返回 nil → 跳过该任务
- Tab 重新打开后 → 如果 tabID 能匹配 → 恢复执行
- 这是最安全的方式，避免误删用户配置的任务

### 2.7 触发时的行为（在聊天框中的表现）

```
10:15 [定时任务] Code Review — remot
10:15 检查 SunNull/remot 仓库是否有 code-review 标签的新 Issue，有则审查...
```

消息以 `ctrl.SubmitDisplay(input, input)` 方式注入，`display` 为 `"[定时任务] <任务名称>"`，`input` 为 `"[定时任务] <任务名称>\n\n<任务描述>"`。

这样：
- 聊天框显示简洁的任务名称
- Agent 收到完整上下文（任务名 + 描述）
- Agent 按描述执行（调工具 → 审查 → 反馈）
- 结果在聊天框可见

---

## 3. 改动清单及冲突分析

### 3.1 新增文件

| # | 文件 | 行数（估） | 说明 |
|---|------|-----------|------|
| 1 | `desktop/scheduler/types.go` | ~30 | TaskType, ScheduledTask 类型 |
| 2 | `desktop/scheduler/scheduler.go` | ~180 | 引擎：load/save/ticker/check/computeNextRun |
| 3 | `desktop/scheduler/api.go` | ~80 | Wails 绑定方法（App 上的新方法） |
| 4 | `desktop/frontend/src/components/ScheduledTasksPage.tsx` | ~250 | 设置面板的定时任务页签 |
| 5 | `desktop/frontend/src/components/ScheduledTaskEditModal.tsx` | ~150 | 新建/编辑弹窗 |

### 3.2 修改文件

| # | 文件 | 改动 | 冲突概率 |
|---|------|------|---------|
| 1 | `desktop/app.go` | 新增 scheduler 字段（~2 行）；startup 加 `goSafe("scheduler", ...)`（~2 行） | **低** — impports 可能冲突 |
| 2 | `desktop/frontend/src/lib/types.ts` | SettingsTab 加 `"tasks"`（1 行）；新增 ScheduledTask 接口（12 行） | **极低** |
| 3 | `desktop/frontend/src/lib/bridge.ts` | AppBindings 新增 6 个方法签名；mock 新增 6 个空实现 | **低** |
| 4 | `desktop/frontend/src/components/SettingsPanel.tsx` | settingsTabLabel 加 case "tasks"（2 行）；settingsTabMeta 加 case "tasks"（2 行）；SETTINGS_TABS 加 "tasks"（1 行）；渲染 switch 加 "tasks" 分支（3 行） | **低** |
| 5 | `desktop/frontend/src/locales/en.ts` | 新增 ~15 个 i18n key | **极低** |
| 6 | `desktop/frontend/src/locales/zh.ts` | 新增 ~15 个 i18n key | **极低** |
| 7 | `desktop/frontend/src/locales/zh-TW.ts` | 新增 ~15 个 i18n key | **极低** |

### 3.3 不改的文件

- `internal/` — 0 文件
- `desktop/tabs.go` — 0 改动
- `desktop/main.go` — 0 改动
- `desktop/settings_app.go` — 0 改动（定时任务不走 config 体系，独立 JSON 文件）
- `reasonix.toml` — 0 改动

### 3.4 总工作量

| 类别 | 文件数 | 代码行数 |
|------|--------|---------|
| Go 新增 | 3 | ~290 |
| Go 修改 | 1 | ~4 |
| TS 新增 | 2 | ~400 |
| TS 修改 | 6 | ~50 |
| **合计** | **12** | **~744** |

---

## 4. 触发流程完整示意

```
Ticker (每 5 秒)
  │
  ├─ check()
  │   ├─ task.Enabled == false → skip
  │   ├─ task.NextRun > now → skip
  │   ├─ ctrlByTabID(task.TabID) == nil → skip（tab 关闭或未就绪）
  │   └─ task 到期 →
  │       SubmitToTab(task.TabID, prompt)
  │       ├─ Ctrl.SubmitDisplay(display, input)
  │       │   ├─ session 注入 user message
  │       │   ├─ agent.Run(ctx, input) → tool calls → 结果
  │       │   └─ tabEventSink → runtime.EventsEmit → webview → UI 更新
  │       └─ 用户看到聊天框多了一条消息和 Agent 的回复
  │
  ├─ computeNextRun(task) → NextRun 更新
  └─ save() → 写入 JSON
```

---

## 5. 边界情况处理

| 场景 | 行为 |
|------|------|
| Tab 关闭后任务到期 | `ctrlByTabID` 返回 nil → skip，不报错 |
| Tab 重新打开 | 下次 tick 时 `ctrlByTabID` 非 nil → 恢复执行 |
| 任务描述为空 | API 层校验拒绝 |
| JSON 文件不存在 | Scheduler.Start() 创建空文件 |
| JSON 文件损坏 | 加载失败 → log 错误 → 继续运行（不崩溃），下次 save 覆盖 |
| 多个任务同时到期 | 串行 SubmitToTab（每个调一次） |
| Agent 正在忙（running=true） | SubmitToTab 仍然注入消息，排队执行 |
| Desktop 关闭 | `beforeClose` → `a.scheduler.Stop()` → ticker 退出 |
| 一次性任务过期 | 不过期——`Enabled` 不变，Agent 执行完可手动禁用 |

---

## 6. 暂不实现（后续迭代）

- 通知方式选择（静默/通知/仅日志）
- 全局任务（不绑定 tab）
- 任务执行历史日志
- 从聊天框里直接创建任务（自然语言 → Agent 调 API 创建）
- 定时任务结果邮件/推送通知
