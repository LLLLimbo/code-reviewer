# code-reviewer

一个轻量的代码评审机器人服务。它监听 GitLab Webhook，在满足触发条件后自动：
- 使用配置中的凭据克隆仓库到临时目录（单个 commit：`./tmp-repo-<commit_id>`；Merge Request：`./tmp-repo-mr-<mr_iid>`）；
- 读取 `prompts.md`（可被本地文件覆盖），将其中的占位符替换为事件上下文变量；
- 调用配置的评审 CLI（`claude`、`codex` 或 `qodercli`）执行评审；
- 将评审输出写入 `./outputs`，并在 MR 场景中自动回推为 GitLab Merge Request 评论。

> 提示
> 1) Webhook 立即返回 200，克隆与评审在后台异步执行。
> 2) 默认支持 GitLab（Push/Merge Request/Note Hook），其他来源可扩展策略接口进行对接。

---

## 目录
- 功能概览
- 触发条件
- 运行原理与接口
- 目录结构
- 先决条件
- 构建方式（本地 Go）
- 启动方式（本地）
- 调试方式
- 配置说明（config.yml）
- prompts.md 约定
- 评审输出与回推
- Docker 构建与启动
- GitLab Webhook 配置示例
- 常见问题（FAQ）

---

## 功能概览
- 提供 `GET /health` 健康检查。
- 监听 `POST /gitlab/webhook`，支持 Push、Merge Request 和 Note 三类 GitLab 事件。
- Push 事件仅在提交说明包含 `@reviewer` 时触发评审。
- Merge Request 事件在 MR 被创建/重新打开时触发评审并自动回帖。
- 对 MR 的评论事件（Note）在包含 `@code-review-robot` 时触发补充评审。
- 支持三种评审执行器（通过 `config.yml` 配置）：
  - `claude`（默认，执行 `claude --verbose --permission-mode bypassPermissions -p <prompt>`）
  - `codex`（执行 `codex --yolo --sandbox workspace-write exec --skip-git-repo-check <prompt>`）
  - `qodercli`（执行 `qodercli --print <prompt> --allowed-tools=READ,WRITE --yolo`）
- 支持为不同 Git 主机配置独立的访问令牌（Personal Access Token）。

## 触发条件
- **Push Hook**：任一 commit message 包含 `@reviewer`。
- **Merge Request Hook**：`object_attributes.action` 为 `open`/`opened`/`reopen`/`reopened`。
- **Note Hook**：目标为 Merge Request 且评论文本包含 `@code-review-robot`，同时忽略机器人自身的评论以避免循环。

## 运行原理与接口
- 健康检查：`GET /health` -> `200 OK` 文本 `OK`。
- Webhook：`POST /gitlab/webhook`
  - 解析请求头 `X-Gitlab-Event` 与完整 payload；
  - 命中触发条件后，后台执行克隆仓库、渲染 prompts、调用 CLI、保存输出、（必要时）回推 MR 评论、清理临时目录。
  - 若事件未命中任何策略，将记录日志并忽略。

## 目录结构
```
.
├─ Dockerfile                  # 多阶段构建：Go 二进制 + Node 运行时（全局安装评审 CLI）
├─ config.yml                  # 服务、提供方和 Git 主机令牌配置
├─ go.mod / go.sum
├─ main.go                     # 服务主程序（Gin）
├─ events.go                   # GitLab Webhook payload 定义与辅助函数
├─ strategies.go               # Push/Merge Request/Note 事件策略
├─ git.go                      # Git 克隆、目录管理与令牌匹配
├─ gitlab.go                   # GitLab API 调用（发布 MR Note）
├─ runner.go                   # 评审执行器封装与超时控制
├─ prompts.go                  # prompt 模板读取与占位符替换
├─ prompts.md                  # 默认评审提示模板，可被本地文件覆盖
├─ outputs/                    # 评审输出目录（建议持久化挂载）
└─ package.json                # 仅占位；CLI 在容器内全局安装
```

## 先决条件
- Go 1.24+
- 已安装 Git（服务克隆仓库需要 `git` 命令）
- 评审 CLI 对应的认证材料（如 `~/.claude`、`~/.codex` 等）
- GitLab Personal Access Token（需具备 `read_repository` 以克隆仓库，若需自动回帖建议包含 `api` 或 `write_api` 权限）
- Docker 运行时（可选，推荐通过卷挂载认证目录到容器用户 `node` 的家目录 `/home/node`）

## 构建方式（本地 Go）
- 编译：
```
go build -o code-reviewer .
```
- 直接运行：
```
go run . -config config.yml
```

## 启动方式（本地）
```
# 可选：更改端口与令牌
# -port 27101                     覆盖 config.yml 的端口
# -git-host http://gitlab.example 将该主机与 -git-token 配合注入到配置中
# -git-token <PAT>               上述主机对应的访问令牌
# -default-git-token <PAT>       作为兜底使用

GIN_MODE=release go run . -config config.yml
```
启动后默认监听 `config.yml` 中配置的端口，例如 `:27101`。

## 调试方式
- 切换 Gin 模式：
```
# 更详细日志
$env:GIN_MODE="debug"       # PowerShell
# 或
export GIN_MODE=debug        # bash/zsh
```
- 本地直接触发：向 `POST http://localhost:27101/gitlab/webhook` 发送一份示例 payload（Push/MR/Note 均可），确保满足各自的触发条件。
- 查看日志：服务会打印克隆、CLI 调用、输出写入、回帖及清理等关键步骤日志。
- CLI 超时：由 `provider.timeout`（分钟）控制，超时将终止子进程。

## 配置说明（config.yml）
```
provider:
  cli: codex          # 可选：claude | codex | qodercli（默认：claude）
  timeout: 10         # 评审 CLI 超时（分钟）

git:
  - url: http://gitlab.example:32303  # Git 主机基址（用于按 host 匹配）
    access_token: <YOUR_GIT_PAT>      # 访问令牌，需具备 read_repository 等权限

server:
  port: 27101
```
- CLI 选择逻辑：
  - `claude` -> 执行 `claude --verbose --permission-mode bypassPermissions -p <prompt>`
  - `codex`  -> 执行 `codex --yolo --sandbox workspace-write exec --skip-git-repo-check <prompt>`
  - `qodercli` -> 执行 `qodercli --print <prompt> --allowed-tools=READ,WRITE --yolo`
- 令牌匹配：优先按 `repoURL` 的 host 精确匹配 `git[].url` 的 host；未命中则按 `repoURL` 前缀匹配；命令行 `-default-git-token` 作为兜底。
- 命令行覆盖：
  - `-config` 指定配置文件路径
  - `-port` 覆盖监听端口
  - `-git-host/-git-token` 向配置中注入或替换某主机的令牌
  - `-default-git-token` 当无法匹配主机时作为兜底令牌

## prompts.md 约定
- 服务内置了仓库根目录下的 `prompts.md`，同时允许通过同名本地文件覆盖（优先级：本地 > go:embed）。
- 模板支持以下占位符（全部以 `${...}` 形式书写）：
  - `commit_id`：Push 事件中的目标 commit ID。
  - `type`：当前评审类型（单个 commit / Merge Request）。
  - `mr_iid`、`mr_source_branch`、`mr_target_branch`：Merge Request 事件上下文。
- 建议针对不同类型输出到约定的文件：
  - 单个 commit：`./outputs/output-${commit_id}.md`
  - Merge Request：`./outputs/output-mr-${mr_iid}.md`
- 示例模板已经包含了常用 Git 命令和输出路径，可按需调整。

## 评审输出与回推
- 单个 commit：仅保存为 `./outputs/output-<commit_id>.md`，供后续人工查看或自定义处理。
- Merge Request：保存为 `./outputs/output-mr-<mr_iid>.md` 后，会读取该文件内容并通过 GitLab API 自动发布为 MR 评论。
- 自动回推依赖匹配到的 GitLab PAT；若缺少权限，将在日志中打印失败原因但不会阻塞主流程。

## Docker 构建与启动

### 构建镜像
```
docker build -t code-reviewer:latest .
```

### 典型启动方式（来自需求示例）
```
docker run -d --name reviewer \
  -p 27101:27101 \
  -v ./config.yml:/work/config.yml \
  -v D:\Develop\project\go\code-reviewer\.codex:/home/node/.codex \
  -v ./prompts.md:/work/prompts.md \
  -v ./outputs:/work/outputs \
  -v D:\Develop\project\go\code-reviewer\.claude:/home/node/.claude \
  code-reviewer:latest
```
- 容器入口点为编译好的二进制 `code-reviewer`，工作目录 `/work`。
- 将宿主机的认证目录挂载到容器内 `/home/node/.codex`、`/home/node/.claude`（容器内用户为 `node`）。
- 将 `config.yml`、`prompts.md`、`outputs/` 以卷的形式挂载，便于修改与持久化。

### Linux/macOS 启动示例
```
docker run -d --name reviewer \
  -p 27101:27101 \
  -v $PWD/config.yml:/work/config.yml \
  -v $HOME/.codex:/home/node/.codex \
  -v $PWD/prompts.md:/work/prompts.md \
  -v $PWD/outputs:/work/outputs \
  -v $HOME/.claude:/home/node/.claude \
  code-reviewer:latest
```

## GitLab Webhook 配置示例
- 在项目 Settings -> Webhooks：
  - URL: `http://<你的主机或网关>:27101/gitlab/webhook`
  - 触发：至少勾选 `Push events`、`Merge request events`、`Comments`（对应 Note Hook），以启用全部策略
  - Secret Token：当前实现未校验，可留空（生产建议在网络层限制来源 IP）
  - SSL 验证：按需
- Push 事件需在 commit message 中包含 `@reviewer`。
- Merge Request 事件会在创建/重新打开时自动触发一次评审。
- 若需手动补充评审，可在 MR 评论中 @`code-review-robot`。

## 常见问题（FAQ）
- Q: 评审没有触发？
  - 检查是否勾选了对应的 Webhook 事件；
  - 检查 Push 提交说明是否包含 `@reviewer`，或评论中是否 @`code-review-robot`；
  - 检查 `config.yml` 的 Git 主机与 PAT 是否正确；
  - 查看服务日志是否成功克隆仓库、执行 CLI。
- Q: 输出文件在哪里？
  - Push：`./outputs/output-<commit_id>.md`
  - Merge Request：`./outputs/output-mr-<mr_iid>.md`，同时自动同步为 MR 评论。
- Q: 自动回帖失败怎么办？
  - 确认匹配到的 PAT 具备 `api` 或 `write_api` 权限；
  - 检查 `outputs` 目录是否挂载/可写；
  - 查看日志定位 GitLab API 的返回信息。
- Q: 如何调整超时？
  - 修改 `config.yml` 中的 `provider.timeout`（单位：分钟）。

---
