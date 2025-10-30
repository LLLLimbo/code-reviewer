# Code Reviewer 在 Kubernetes 上的部署指南（中文）

本指南基于当前仓库 `k8s/` 目录下的清单文件（Deployment、Service、ConfigMap）编写，逐步指导你在 Kubernetes 集群中部署本应用。

## 1. 前置条件
- 一个可用的 Kubernetes 集群（v1.20+）。
- 已安装并配置 `kubectl`，可访问目标集群。
- 已准备好容器镜像仓库的拉取权限（如使用私有仓库）。
- 若使用第三方大模型服务（如 Anthropic Claude），需准备对应的 API Key 与 Base URL。

## 2. 清单文件说明
- `k8s/configmap.yaml`
  - 提供应用运行所需的配置文件，包含：
    - `/work/config.yml`：主配置（包含 GitLab 地址、Token、端口等）。
    - `/work/.claude/settings.json`、`/work/.codex/auth.json`、`/work/.codex/config.toml`：不同提供商的 CLI 环境/鉴权配置。
  - 这些文件由 `Deployment` 中的 `initContainer` 拷贝到工作目录 `/work`。
- `k8s/deployment.yaml`
  - 定义应用 `Deployment`。容器镜像、探针、环境变量、卷挂载等在此配置。
  - 通过 `initContainers` 将 `ConfigMap` 内容拷贝至空目录卷 `emptyDir`，供主容器只读使用。
  - 通过环境变量从 `Secret` 注入大模型服务的鉴权信息。
- `k8s/service.yaml`
  - 定义 `ClusterIP` 类型的服务，暴露容器端口 `27101`（命名为 `http`）。
  - 可搭配 `Ingress` 或修改为 `NodePort/LoadBalancer` 对外暴露。

> 说明：当前仓库未包含 CRD（自定义资源定义）文件，仅包含标准工作负载与配置清单。以下文档以这些清单为准进行部署。

## 3. 命名空间（可选）
如需在特定命名空间部署，先创建命名空间：

```powershell
kubectl create namespace reviewer
```

后续命令可追加 `-n reviewer` 指定命名空间。

## 4. 准备 Secret（大模型服务鉴权）
`deployment.yaml` 通过环境变量从 `Secret` 读取以下键：
- `anthropic-secret`
  - `apiKey`：`ANTHROPIC_API_KEY`
  - `baseUrl`：`ANTHROPIC_BASE_URL`（如使用官方端点，可留空或不设置）

创建示例（PowerShell）：

```powershell
# 替换为你的真实 Key/URL
$API_KEY = "REPLACE_WITH_REAL_KEY"
$BASE_URL = ""  # 可留空；如使用代理/私有网关，填其地址

kubectl create secret generic anthropic-secret `
  --from-literal=apiKey=$API_KEY `
  --from-literal=baseUrl=$BASE_URL `
  -n reviewer
```

> 若不使用 Anthropic，可据此模式为其他提供商创建 Secret，并在 `deployment.yaml` 中调整环境变量注入。

## 5. 编辑 ConfigMap 配置（必要）
打开 `k8s/configmap.yaml`，至少需要修改以下内容：

- `data.config.yml`：
  ```yaml
  provider:
    cli: claude      # 或 codex / qodercli（与实际可用的 CLI 对齐）
    timeout: 10
  git:
    - url: http://gitlab.local:32303   # 修改为你的 GitLab 地址
      access_token: "REPLACE_ME"       # 修改为 GitLab Personal Access Token（必要权限：读取项目、MR、提交等）
  server:
    port: 27101
  ```
- 如使用 `claude`：可在 `.claude_settings.json` 中保留最小改动；Key 将通过 `Secret` 注入环境变量。
- 如使用 `codex`：在 `.codex_auth.json`、`.codex_config.toml` 中填写鉴权与运行参数（如有需要）。

编辑完成后保存文件。

## 6. 配置镜像与镜像拉取凭据
- 在 `k8s/deployment.yaml` 中设置镜像：
  ```yaml
  image: harbor.test.eslink.net.cn/k8s-qa/code-reviewer:latest
  ```
  请替换为实际可访问的仓库与 Tag。

- 若仓库为私有，先创建 `imagePullSecrets`：
  ```powershell
  kubectl create secret docker-registry regcred `
    --docker-server=harbor.example.com `
    --docker-username=your-user `
    --docker-password=your-password `
    --docker-email=you@example.com `
    -n reviewer
  ```
  然后在 `deployment.yaml` 的 Pod 模板中添加：
  ```yaml
  spec:
    imagePullSecrets:
      - name: regcred
  ```

## 7. 应用清单
按顺序应用（命名空间按需添加 `-n reviewer`）：

```powershell
kubectl apply -f k8s/configmap.yaml -n reviewer
kubectl apply -f k8s/deployment.yaml -n reviewer
kubectl apply -f k8s/service.yaml -n reviewer
```

## 8. 验证部署
- 查看 Pod 与事件：
  ```powershell
  kubectl get pods -n reviewer
  kubectl describe pod <POD_NAME> -n reviewer
  kubectl logs deploy/code-reviewer -n reviewer
  ```
- 健康检查（端口 27101，路径 `/health`）：
  - 集群内：`Service` 已暴露名为 `http` 的端口。
  - 本地临时转发：
    ```powershell
    kubectl port-forward svc/code-reviewer 27101:27101 -n reviewer
    curl http://127.0.0.1:27101/health
    ```
  - 预期返回：`OK`

## 9. 对外暴露（可选）
当前 `Service` 类型为 `ClusterIP`。如需对外：
- 使用 `Ingress`（建议在生产环境使用；需安装 Ingress Controller，如 NGINX Ingress）：
  - 新建 `Ingress`，将主机名/路径转发至 `code-reviewer` 服务的 `http` 端口。
- 或将 `Service` 修改为 `NodePort/LoadBalancer` 类型（根据集群环境选择）。

## 10. 常见运维操作
- 更新配置（ConfigMap 内容变更）：
  ```powershell
  kubectl apply -f k8s/configmap.yaml -n reviewer
  # 触发滚动重启以加载新配置
  kubectl rollout restart deploy/code-reviewer -n reviewer
  kubectl rollout status deploy/code-reviewer -n reviewer
  ```
- 更新镜像：
  ```powershell
  kubectl set image deploy/code-reviewer app=<your-registry>/code-reviewer:<tag> -n reviewer
  kubectl rollout status deploy/code-reviewer -n reviewer
  ```
- 回滚：
  ```powershell
  kubectl rollout undo deploy/code-reviewer -n reviewer
  ```

## 11. 疑难排查
- `InitContainer` 失败：
  - 检查 `configmap.yaml` 是否语法正确、键名与拷贝路径一致（`/config/*` → `/work/*`）。
  - 查看事件与日志：`kubectl describe pod ...`、`kubectl logs <init-pod> -c init-config`。
- 探针失败（就绪/存活）：
  - 确认应用监听端口与 `config.yml.server.port`、`service.yaml` 一致（27101）。
  - 使用 `port-forward` 本地访问 `/health` 验证。
- 镜像拉取失败：
  - 确认镜像地址与标签正确；私有仓库需配置 `imagePullSecrets`。
- 无法访问外部大模型服务：
  - 检查 `Secret` 是否创建、键名是否与 `deployment.yaml` 匹配（`apiKey`、`baseUrl`）。
  - 如需代理/私网网关，确认 `baseUrl` 与网络连通性。
- GitLab 访问失败：
  - 确认 `config.yml.git[0].url` 与 `access_token` 正确，Token 权限足够。

## 12. 清理卸载
```powershell
kubectl delete -f k8s/service.yaml -n reviewer
kubectl delete -f k8s/deployment.yaml -n reviewer
kubectl delete -f k8s/configmap.yaml -n reviewer
kubectl delete secret anthropic-secret -n reviewer
kubectl delete namespace reviewer   # 如专用命名空间
```

## 13. 附录：与应用行为的对应关系
- 健康检查：应用在 `/health` 返回 `OK`（见 `main.go`）。
- 端口：默认由 `config.yml.server.port` 控制，若缺省则应用使用 8080；清单中固定为 27101，请保持一致。
- GitLab Webhook：应用提供 `/gitlab/webhook` 端点用于接收 GitLab 事件；部署对外后，在 GitLab 项目设置中配置 Webhook 指向该地址。
- 初始化文件：`initContainer` 将 `ConfigMap` 中的键复制到 `/work`，主容器通过挂载该目录读取配置与提示词。

如需进一步的 Ingress 示例或 Helm 化部署，请告知你的期望域名/路径与集群环境（如是否有 LoadBalancer/Ingress Controller），我可以补充对应示例清单。
