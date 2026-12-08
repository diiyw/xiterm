<img src="assets/icons/xiterm.png" alt="" width="80" height="80">

# XiTerm

**基于 [Onix](https://github.com/onix-engine/onix) 构建**

用标签页切换项目和 SSH 会话，分屏并排运行命令、查看日志。XiTerm 是一款适用于 **macOS、Linux 和 Windows** 的原生桌面终端，支持 GPU 加速和历史输出搜索。

XiTerm is a native terminal for macOS, Linux, and Windows with tabs, split panes, and scrollback search.

**[下载 XiTerm 最新版 / Download](https://github.com/diiyw/xiterm/releases/latest)** · [安装指南](#下载与安装) · [快速上手](#快速上手) · [快捷键](#快捷键)

![XiTerm 在 Linux 上的实际界面。左侧显示 Git 提交，右侧高亮示例日志中的 WARN，顶部可切换标签页。](docs/screenshot.png)

## 下载与安装

在最新版的 **Assets** 列表中选择与你的系统和处理器匹配的文件。每个安装包都附带 `.sha256` 校验文件。[打开下载页](https://github.com/diiyw/xiterm/releases/latest)

| 平台 | 文件名后缀 | 安装和启动 |
| --- | --- | --- |
| macOS 13.3+ · Apple Silicon | `macos-arm64.dmg` | 打开 DMG，将 **XiTerm.app** 拖入「应用程序」。 |
| macOS 13.3+ · Intel | `macos-amd64.dmg` | 打开 DMG，将 **XiTerm.app** 拖入「应用程序」。 |
| Linux x86-64 | `linux-amd64.tar.gz` | 解压后运行 `./bin/xiterm`。需要图形桌面和 OpenGL 系统库。 |
| Windows 10 1809+ / Windows 11 x64 | `windows-amd64.msi` | 使用管理员权限运行 MSI，然后从「开始」菜单启动 **XiTerm**。 |

macOS 安装包使用临时签名（ad-hoc），尚未经过 Apple 公证。Windows 安装包和程序当前未签名。Linux 若要集成到桌面菜单，可将解压后的 `bin/` 和 `share/` 安装到 `~/.local/`。

## 快速上手

1. 启动 XiTerm 就会进入本地 Shell，可以直接运行平常使用的命令。
2. 按 `Ctrl+Shift+D`（macOS `Cmd+D`）左右分屏，一边启动服务，一边查看日志。按 `Ctrl+Shift+T`（macOS `Cmd+T`）为另一个项目打开标签页。
3. 按 `Ctrl+Shift+F`（macOS `Cmd+F`）搜索当前面板的历史输出，按 `Enter` 跳到下一处匹配。

## 主要功能

- **标签页与分屏**。在同一窗口管理多个独立会话，横向或纵向分屏，拖动分隔线调整大小。
- **历史搜索与链接**。搜索滚动历史并逐个跳转，点击 HTTP(S) 地址或 OSC 8 超链接可在默认浏览器中打开。
- **剪贴板与文件路径**。复制、粘贴文本，拖入文件可插入带引号的路径。OSC 52 支持写入系统文本剪贴板。可粘贴截图供支持 OSC 5522 粘贴通知的应用读取，普通会话也可将截图作为临时 PNG 文件路径粘贴。[OSC 5522 协议说明](https://sw.kovidgoyal.net/kitty/clipboard/#allowing-terminal-applications-to-respond-to-paste-events)
- **Shell Profiles**。为每个配置指定 Shell、启动参数、起始目录和环境变量，也可直接启动指定主机的 SSH 会话。
- **原生渲染与字体**。使用 GPU 渲染，支持真彩色、UTF-8 和双列中文，内置 JetBrains Mono NL Nerd Font Mono，缺失字形由系统字体补齐。
- **ZMODEM 文件传输**。在 Linux 和 macOS 的 SSH 会话中使用 `rz` 和 `sz` 上传或下载文件，支持多文件和取消。

## 快捷键

| 操作 | Linux / Windows | macOS |
| --- | --- | --- |
| 新建标签页 | Ctrl+Shift+T | Cmd+T |
| 关闭面板 | Ctrl+Shift+W | Cmd+W |
| 左右分屏 | Ctrl+Shift+D | Cmd+D |
| 上下分屏 | Ctrl+Shift+E | Cmd+E / Cmd+Shift+D |
| 搜索历史 | Ctrl+Shift+F | Cmd+F |
| 复制 / 粘贴 | Ctrl+Shift+C / V | Cmd+C / V |
| 切换标签页 | Ctrl+Tab / Ctrl+Shift+Tab | Ctrl+Tab / Ctrl+Shift+Tab |
| 按序号选择标签页 | Alt+1…9 | Option+1…9 |
| 切换面板 | Alt+← / → | Option+← / → |
| 选择 Profile | Ctrl+Shift+P | Cmd+P |
| 打开设置 | Ctrl+Shift+, | Cmd+, |
| 保存设置 | Ctrl+Shift+S | Cmd+S |
| 放大 / 缩小 / 重置字号 | Ctrl+Shift+= / - / 0 | Cmd+= / - / 0 |
| 清理历史并重绘 | Ctrl+Shift+K | Cmd+K |
| 全屏 / 快捷键帮助 | F11 / F1 | F11 / F1 |

右键菜单也可新建标签页、分屏、复制粘贴和打开设置。搜索时用 `Enter` / `Shift+Enter` 跳转到下一个 / 上一个匹配，按 `Esc` 回到终端。普通终端屏幕中用 `PageUp` / `PageDown` 翻页，`Shift+Home` / `Shift+End` 跳到最早历史或当前输出。使用备用屏幕的全屏程序会接收这些按键。

当终端应用捕获鼠标时，按住 `Shift` 可拖选文本，按住 `Ctrl`（macOS 也可用 `Cmd`）单击可打开链接。

## rz / sz 文件传输

Linux 和 macOS 的本机与远端都需要安装 `lrzsz`。启动 XiTerm 时，本机的 `rz`、`sz` 必须在 `PATH` 中。Linux 的文件选择框还需要 `xdg-desktop-portal` 和对应的桌面后端。

```sh
# Debian / Ubuntu
sudo apt install lrzsz

# macOS
brew install lrzsz
```

在 XiTerm 中通过 `ssh` 登录远端后，执行 `rz` 会打开本机文件选择框，选中的文件上传到远端当前目录。执行 `sz file1 file2` 会让你选择本机保存目录，遇到同名文件时自动重命名下载项。可在文件选择框中取消，也可在传输面板按 `Ctrl+C` 或 `Esc` 中止。

## 配置

打开 **Settings** 并保存即可生成配置文件。可以直接编辑 JSON，重启后生效。也可运行 `xiterm -print-default-config` 查看默认设置，或用 `xiterm -config /path/to/config.json` 指定文件。

默认 Profile 在 macOS 和 Linux 使用 `$SHELL`，未设置时使用 `/bin/sh`。Windows 使用 `COMSPEC`，未设置时使用 `cmd.exe`。

| 平台 | 默认配置路径 |
| --- | --- |
| macOS | `~/Library/Application Support/xiterm/config.json` |
| Linux | `~/.config/xiterm/config.json`，优先遵循 `XDG_CONFIG_HOME` |
| Windows | `%AppData%\xiterm\config.json` |

例如，以下配置增加一个本地 Zsh Profile。请将 Shell 和起始目录换成当前系统上的路径。

```json
{
  "default_profile": "Local",
  "font_size": 15,
  "scrollback": 10000,
  "profiles": [
    {
      "name": "Local",
      "shell": "/bin/zsh",
      "args": ["-l"],
      "directory": "/home/yourname",
      "env": ["EDITOR=vim"]
    }
  ]
}
```

用 `font_path` 设置自定义 TTF/OTF 字体，或将 `scrollback` 设为 `0` 来关闭历史。新标签页和分屏继承当前 Profile 与 Shell 通过 OSC 7 报告的本地目录。也可用 `xiterm -directory /path/to/project` 从指定目录打开。[在 Zsh 中启用目录继承](docs/development.md#shell-目录继承)

## 开发

XiTerm 使用 Go 和 [Onix](https://github.com/onix-engine/onix) 构建。源码构建、测试、打包和图标生成方法见 [开发指南](docs/development.md#从源码构建)。终端历史、渲染和内存使用的实现细节见 [内存优化记录](docs/memory-optimization.md)。
