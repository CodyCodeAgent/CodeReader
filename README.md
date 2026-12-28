# Code Reader

在开发机上运行的只读代码浏览器。打开首页先选工作区，再浏览文件、检索代码、查看 Go 定义和 Git 差异。前端由 CodeMirror 6 驱动，静态资源内嵌在 Go 二进制中。搜索直接读取磁盘，无需启动 gopls、下载业务依赖或等待全仓索引。

## 快速开始

准备 Go 1.24 或更新版本、C 编译器（CGO）、Node.js 22、npm、Make、Git 和 [ripgrep](https://github.com/BurntSushi/ripgrep)。

```sh
git clone https://github.com/CodyCodeAgent/CodeReader.git
cd CodeReader
./run.sh -root /path/to/projects
```

首次启动自动构建。访问 [http://127.0.0.1:8787](http://127.0.0.1:8787)，输入工作区名称过滤，用方向键和 Enter 打开。顶部的工作区菜单可随时切换。切换后重置标签页、搜索和对比目标。

已有构建产物时，运行环境只需二进制、Git、rg 和对应的系统运行库。可直接运行 `./code-reader -root /path/to/projects -port 8787`。启动脚本也支持环境变量 `CODE_READER_ROOT` 和 `PORT`，默认使用调用时的当前目录和端口 8787。

## 工作区怎么划分

`-root` 由部署者指定。默认 `-layout auto` 根据目录结构判断。也可以显式指定下列布局。

| 布局 | 工作区列表 | 适用场景 |
| --- | --- | --- |
| `folders` | 根目录下的一级可见子目录 | 多个项目或分组目录 |
| `project` | 根目录本身 | 单个仓库、源码目录 |
| `services` | `services` 和 `worktrees` 下的各个工作区 | 基线与多个并行开发分支 |

例如，以下结构可以用 `./run.sh -root /path/to/code -layout services` 启动。

```text
code/
  services/
    api/
    web/
  worktrees/
    feature-a/
      services/
        api/
    feature-b/
      web/
```

选择 `feature-a` 后，文件树、全部仓库搜索、定义跳转、引用和改动对比只使用该工作区的 `api`。要看基线的 `web`，可以切到 `services`。工作区支持直接放置独立项目，也支持放入其 `services/` 目录，空的子模块占位目录会跳过。多个项目可以使用 `.git`、`go.mod`、`package.json`、`Cargo.toml` 或 `pyproject.toml` 标识。

## 阅读和检索

| 操作 | 快捷键或入口 |
| --- | --- |
| 全文检索、文件、Go 符号 | Ctrl K，支持切换当前仓库或工作区内全部仓库 |
| 按文件名或路径打开 | Ctrl P |
| 当前文件查找、跳转到行 | Ctrl F、Ctrl G |
| 跳转到 Go 定义 | F12 或 Ctrl 单击标识符 |
| 查找同名引用和可能的调用点 | 点击方法名后按 Shift F12，或点「引用」 |
| 后退、前进 | Alt ←、Alt → |
| 复制定位链接 | 代码区右上角的链接按钮 |

macOS 可以用 ⌘ 代替 Ctrl。定位链接包含工作区、仓库、文件和行号，可以直接打开。手动展开目录时保持所在位置，导航到文件时自动展开父目录。

Go 定义跳转使用语法树、显式导入、模块路径及部分接收者类型信息。遇到重名会展示候选。引用按单词匹配，可能包含声明、注释或其他类型的同名方法。复杂类型推导、动态分派和构建标签可能影响结果。

## 对比改动

点击左侧分支图标，选择当前仓库或工作区内的多个 Git 仓库。

- **分支已提交** 对比目标分支与 HEAD 的共同祖先到 HEAD 之间的变化。优先读取本地的 `origin/HEAD`，其次尝试 `origin/master`、`origin/main`、`master`、`main`。点击「更改」可填入其他本地分支或远程跟踪分支名，留空恢复默认值。
- **本地未提交** 显示暂存、未暂存和未跟踪的源码改动。同一个文件可以同时出现在两组中。
- 点击文件查看补丁，右侧可按改动区块定位。比较使用本地 Git 数据，不会自动 fetch、切换分支或连接代码托管平台。需要对齐某个合并请求时，请保证本地分支最新并选择对应目标。

## 在远程开发机上运行

服务仅监听 `127.0.0.1`。从本地电脑通过 SSH 转发访问。

```sh
ssh -N -L 8787:127.0.0.1:8787 user@dev-host
```

只在受信任的开发环境运行，选择允许阅读的目录。工作区用于限定浏览范围，服务没有多用户鉴权。本机其他用户也可能访问该端口。不要直接暴露到公网。

支持常见源码、文档与配置文件，单个文本或 Git 输出最大 4 MiB。隐藏路径、符号链接和部分依赖、构建目录不在文件树中。默认检索跳过部分生成文件，每次最多返回 150 条结果，Go 符号检索最多解析 300 个候选文件。Go 声明按内容哈希缓存在用户缓存目录的 `code-reader/symbols-v1.db` 中，缓存不可用时即时解析。

## 开发与测试

```sh
make build
make test
```

更改前端或 Go 代码后重新构建并重启进程。`make test` 执行类型检查、前端打包、Go 竞态检测与覆盖率、go vet 和浏览器回归。浏览器测试使用临时 Git 仓库，默认使用 `/usr/bin/google-chrome`，可通过 `CHROME_BIN` 指定 Chromium 或 Chrome 的路径。
