# Kowalski 快速上手

从零到 `kow run` 在后台跑起来，全部在终端里完成；`kow setup` 每一步都可以重跑。

## 1. 先装好这几个命令

| 命令 | 用途 | 检查 |
|---|---|---|
| `botmux` | Kowalski 读 botmux 的会话 | `botmux --version` |
| `git` | 方向笔记目录用 git 记每次改动 | `git --version` |
| `agy`、`claude`、`codex` 或 `cursor-agent` | Kowalski 判断消息、写笔记用的 LLM CLI，默认 `agy`；用 Cursor CLI 就加 `--llm-cli cursor`，命令不在 `PATH` 或要套一层包装脚本时用 `--llm-bin <路径>` 指定；也可以不装 CLI，改用 `--llm-cli openai` 调 OpenAI 兼容接口 | `agy --version` / `claude --version` / `codex --version` / `cursor-agent --version` |
| `go`（只在本地构建 kow 时要） | 构建 kow | `go version` |
| `npm`（只在改 Dashboard 前端时要） | 构建 `web/`，产物已提交，单纯构建 kow 不需要 | `npm --version` |

只能在 macOS 上由 `kow setup` 托管常驻服务（launchd），紧急决策也用 macOS 通知提醒；其他系统照样能用，`kow run` 要自己起，紧急决策写进 `run.log`。

## 2. 安装 kow

```bash
git clone <kowalski 仓库地址> && cd kowalski
scripts/install.sh                     # 用本地 Go 构建，装到 ~/.local/bin/kow
# 或者装现成的二进制：scripts/install.sh --from <下载地址或本地文件>
```

`~/.local/bin` 不在 PATH 里的话，脚本会提示。

## 3. 预检：kow setup plan

```bash
kow setup plan
```

只读，不改任何东西。每一项是下面三种状态之一：

- `ok`：已经就绪；
- `pending`：`install` 会做；
- `blocked`：要你先处理，表格下面「To do first」写了怎么做（缺命令、缺参数）。

`skipped` 表示这台机器用不上，比如没装 Codex 就不写 Codex 的 hooks。

常用参数：

- `--notes-dir ~/Obsidian/work`：把方向笔记放进你已有的 Obsidian 库（默认 `~/.kowalski/notes`，也可以直接在 Obsidian 里把它作为库打开）；
- `--llm-cli openai --llm-model <模型> [--llm-base-url <地址>] [--llm-api-key-env <变量名>]`：用 OpenAI 兼容接口，key 只从环境变量读，不落盘；
- `--urgent-botmux-notify --urgent-bot <app id> --user <open_id>`：紧急决策除了 macOS 通知，再经 botmux 私聊你。

## 4. 安装：kow setup install

```bash
kow setup install
```

参数和 `plan` 一样。它按顺序做：

1. 写 `~/.kowalski/config.json`，建 `kowalski.db`；
2. 建方向笔记目录：`directions/`、`knowledge/`、`archive/`、`INDEX.md`，并 `git init`；
3. 往 botmux 和已安装的 Claude Code / Codex / Antigravity / Cursor（`~/.cursor/hooks.json`）里加 Kowalski 的 hooks，你自己的 hooks 原样保留（第一次改某个文件前会留一份 `<文件>.bak-before-kow`）；
4. 写 `~/Library/LaunchAgents/com.kowalski.daemon.plist` 并加载，`kow run` 在你登录后自动启动、出错自动拉起，输出在 `~/.kowalski/run.log`。不想要常驻服务就加 `--no-service`。

Codex 只跑用户信任过的 hook：装完后第一次启动 `codex` 会提示 review hooks，选信任即可。

用 `openai` 时，常驻的 `kow run` 看不到你 shell 里的环境变量，要再跑一次 `launchctl setenv <变量名> <key>`。

## 5. 体检：kow setup inspect

```bash
kow setup inspect
```

看 `kow run` 是否在跑、最近一轮 `run.log` 有没有报错、hooks 是否齐全、笔记目录是否就绪。有 `blocked` 时退出码非 0。

## 6. 打开 Dashboard

```bash
kow dashboard current --open
```

`kow run` 同时在本机 `127.0.0.1` 上开一个 Dashboard：决策队列、方向笔记、托管会话、系统健康四页，事项状态、方向归属、批注都能直接在页面上改，`kow run` 每轮跑完页面实时刷新。

- 命令打印的是带 token 的登录链接；打开后浏览器记住登录（Cookie），地址栏里的 token 会被去掉；
- 端口默认沿用上次的，被占用就换一个空闲端口；想固定就用 `--dashboard-port`（或 `config.json` 的 `dashboard_port`）；
- 链接泄露了就 `kow dashboard rotate`：换新 token，已登录的浏览器全部失效，正在跑的 `kow run` 立即生效；
- 不要 Dashboard：`kow run --no-dashboard`。

## 方向笔记

- `kow dir add <方向名>` 建方向，`kow dir assign <方向名> <会话 id>` 把会话归进去；`kow run` 每个 `notes_interval` 把新消息写进 `directions/<方向>.md`；
- 想纠正笔记：直接改文件（下次更新会保留你的改动），或在 Obsidian 里写 `> [!kowalski] 要怎么改`，或在 Dashboard 的方向笔记页选中文字点「💬 批注」，或 `kow dir comment add <方向名> "要怎么改"`；未结批注可以在 Dashboard 卡片上编辑、删除，也可以用 `kow dir comment edit` / `kow dir comment delete`；
- `kow dir notes <方向名>` 看路径和开头，`kow dir notes-history <方向名> [commit]` 看改动历史。

## 从旧版升级

在原目录直接升级：旧版的 `kowalski.db` 原样可用，新版打开时自动迁移，方向、会话、消息、评级、决策项和摘要都保留；旧 `config.json` 里不再用的字段会被忽略。

想先在新目录试用、不动正在跑的旧版：`KOWALSKI_HOME=<新目录> kow migrate --from <旧目录>`，只读旧目录，加 `--dry-run` 只预检。步骤、切换和回滚见 [migration.md](migration.md)。

旧版的方向笔记不在本地，要接着用的话把它导出成 Markdown，再 `kow dir import-note <方向名> <文件.md>`；不导入的话，新笔记从旧笔记停下的地方往后写。

## 升级、换配置、卸载

- **升级**：重新跑 `scripts/install.sh`，再跑 `kow setup install`。kow 二进制变了，install 会重启 `kow run`。
- **换配置**：带上新的参数重跑 `kow setup install`，或直接改 `~/.kowalski/config.json` 后重跑。取值优先级：命令行参数 > 环境变量 `KOWALSKI_*` > `config.json` > 默认值。
- **卸载**：`kow setup reset --yes` 卸掉常驻服务、摘掉 Kowalski 的 hooks，保留 `config.json`、数据库和笔记；加 `--purge` 连 `~/.kowalski` 一起删。

## 多个 Kowalski 目录

`KOWALSKI_HOME` 指向别的目录（比如预览版）时，`kow setup` 只动这个目录自己的 hooks 和服务：hooks 按命令里的 `KOWALSKI_HOME` 区分，服务用 `com.kowalski.daemon.<目录哈希>` 这个单独的 label。

## 只能 ssh 登录的 Mac

没有桌面登录的 Mac 上，launchd 没有 `gui/<uid>` 域，服务会装进 `user/<uid>` 域，机器重启后要再跑一次 `kow setup install` 才会起来。
