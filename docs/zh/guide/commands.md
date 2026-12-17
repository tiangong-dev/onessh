# 命令

## 凭证与存储

| 命令 | 说明 |
| --- | --- |
| `onessh init` | 初始化加密配置 |
| `onessh passwd` | 修改主密码 |
| `onessh add <alias>` | 添加主机 |
| `onessh update <alias>` | 更新主机 |
| `onessh rm <alias>` | 删除主机 |
| `onessh ls [--tag] [--filter]` | 列出主机 |
| `onessh show <alias>` | 查看主机详情 |
| `onessh user`（`ls`、`add`、`update`、`rm`） | 管理 user profile |
| `onessh logout [--all]` | 清除主密码缓存 |
| `onessh log` | 查看最近审计记录（`--last`、`--action`、`--alias`、`--format`）；轮转：`--audit-log-max-size-mb`、`--audit-log-max-backups`、`--audit-log-max-age`、`--audit-log-compress`；子命令 `enable` / `disable` / `status` |
| `onessh agent`（`start`、`stop`、`status`、`clear-all`） | 内存缓存 agent |

## 独立保存与共用登录信息

`add` 默认独立保存登录信息。即使 SSH 用户名相同，也不会自动复用已有配置；配置名称自动生成，不需要手动取名。只有在菜单中明确选择已有登录配置，才会共用用户名和认证信息。独立配置也可以指向同一个私钥文件，不需要复制密钥。

`show <alias>` 和更新成功后的输出会说明登录信息是仅当前主机使用，还是与哪些主机共用。

修改已存密码时，可以使用隐藏输入，避免密码留在命令历史里：

```sh
onessh update macminim6 --password-prompt
```

如果配置被共用，终端会让你选择“仅当前主机独立保存”或“更新全部列出的主机”。上述参数式更新按回车取消；不带参数的完整交互式更新中，范围选择按回车保持登录信息不变，输入 `q` 则取消整个操作，不保存。

也可以明确指定范围：

```sh
onessh update macminim6 --scope host --password-prompt
onessh update macminim6 --scope shared --password-prompt
onessh update macminim6 --scope host
```

`host` 表示独立保存，以后不再跟随共享配置更新。最后一条命令只解除共用，保留现有用户名和认证信息。`shared` 表示更新共用配置。**这些操作只改 OneSSH 保存的值，不会修改远端系统密码。** `--password-prompt` 必须在终端中使用，不能与 `--password` 或 `--key-path` 同时指定。

**旧脚本兼容性变化：** 无终端时，修改共享用户名或认证信息必须加 `--scope host` 或 `--scope shared`；缺少范围会报错且不保存。要保持旧版修改全部共用主机的行为，请加 `--scope shared`。仅修改主机字段、通过 `--user-ref` 切换引用、修改非共享配置不需要指定范围。已有共享关系不会自动迁移。`user update <配置名>` 仍明确修改该配置，并报告受影响的主机。

完整交互式更新不能通过管道输入授权修改共享登录信息；脚本请使用明确的更新参数和范围。已有配置名称优先精确匹配，不会因为去掉点号等字符而改到另一个相似名称的配置。

## SSH 操作

| 命令 | 说明 |
| --- | --- |
| `onessh <alias> [-- ssh-args...]` | 交互式 SSH |
| `onessh exec <alias> <cmd> [args...]` | 非交互执行远程命令 |
| `onessh exec --tag <tag> <cmd>` | 按标签批量执行 |
| `onessh cp <src>... <dst>` | 类 scp 传输（`alias:path`） |
| `onessh cp --tag <tag> files... :/path` | 按标签批量上传 |
| `onessh ping [<alias>]` | 连通性；支持 `--all`、`--tag`、`--filter` |
| `onessh completion`（`bash`、`zsh`、`fish`、`powershell`） | Shell 补全 |
| `onessh version` | 版本与构建信息 |

## 批量选择器

远程相关命令支持 `--all`、`--tag <tag>`、`--filter <glob>`（Go `filepath.Match`，**整串**匹配）。在支持的命令中，标签与 filter 可组合为 AND。使用 `--dry-run` 可仅列出匹配主机而不执行。

## 全局参数

所有命令都可使用：

- `--data <path>` — 覆盖数据目录（默认 `~/.config/onessh/data`，环境变量 `ONESSH_DATA`）。
- `--cache-ttl <duration>` / `--no-cache` — 主密码缓存控制。
- `--agent-socket <path>` / `--agent-capability <token>` — 内存缓存 agent IPC。
- `-q, --quiet` — 抑制非必要输出。
- `--log` — 为本次命令启用审计日志。

更完整的示例见仓库 [README.zh-CN](https://github.com/tiangong-dev/onessh/blob/main/README.zh-CN.md)。
