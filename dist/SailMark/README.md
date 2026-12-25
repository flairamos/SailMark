# SailMark

SailMark 是一个使用 **Go + Gio** 编写的轻量 Markdown 编辑器，交互方式接近 Typora：

打开 Markdown 文件后展示渲染后的内容；双击某个段落，该段会即时切换为显示 Markdown 源码的编辑状态；点击空白处、双击其他段落或按 `Esc` 后，当前段落自动恢复渲染。

当前版本面向 **Windows 10/11 x64**。

## 界面预览

<p align="center">
  <img src="./startpage.png" alt="SailMark 起始页" width="48%">
  <img src="./homepage.png" alt="SailMark 主界面与就地编辑" width="48%">
</p>

<p align="center">
  <img src="./closepage.png" alt="SailMark 未保存提示" width="70%">
</p>

## 操作演示

<p align="center">
  <img src="./example.gif" alt="SailMark 双击段落编辑与恢复渲染演示" width="86%">
</p>

## 功能

- 顶部菜单只保留五个核心操作：打开、保存、关闭、查找、目录
- 欢迎页可直接新建空白文档，也可通过 `Ctrl+N` 新建、`Ctrl+Shift+S` 另存为
- 打开 Markdown 后直接显示渲染结果
- 点击菜单“目录”或按 `Ctrl+T` 打开文档大纲侧栏，按层级缩进展示全部标题；点击标题跳转到对应位置，滚动文档时当前章节自动高亮，目录列表也会自动滚动到该标题
- 双击段落、标题、列表、引用、代码块或表格即可就地编辑，并显示原始 Markdown 语法；单击不会进入编辑状态，方便保留渲染后的内容
- 在渲染视图中按住鼠标拖动即可选择文本（可跨段落），按 `Ctrl+C` 以纯文本复制所选文字，不包含 Markdown 标记与格式；单击空白处或按 `Esc` 取消选择
- 双击进入源码编辑状态后，可选中任意原始 Markdown 文本并按 `Ctrl+C` 复制，保留 `**`、代码围栏等 Markdown 标记与格式
- 支持文档级撤销 / 重做（`Ctrl+Z` / `Ctrl+Y` / `Ctrl+Shift+Z`），覆盖段落编辑、任务勾选与查找替换
- 查找栏支持实时高亮与替换当前 / 全部替换，查找结果自动滚动到当前匹配位置
- 在渲染视图中 `Ctrl+单击` 链接可用系统默认浏览器 / 程序打开；点击任务列表的复选框即可切换完成状态
- 右侧滚动条支持点击轨道跳转与拖动滑块；`PageUp` / `PageDown`、`Home` / `End`、`Ctrl+Home` / `Ctrl+End` 可快速翻页和跳转
- 点击空白处、双击另一段内容或按 `Esc`，当前段落自动恢复渲染
- 编辑时新增空行会自动拆分为新的内容块
- 关闭有未保存修改的文件或窗口时提示保存
- 保留原文件的 LF / CRLF 换行风格
- 支持标题、粗体、斜体、删除线、行内代码、链接、列表、任务列表、引用、代码块、表格、分隔线
- 支持本地 PNG / JPEG / GIF 图片渲染，支持相对路径、绝对路径和 file:// 路径
- 支持 ```mermaid 流程图渲染：`flowchart`/`graph` 方向、`[]`/`()`/`{}` 节点、`-->` 等连线、`&` 分支、`<br>` 换行与中文标签
- 使用 Windows 原生打开 / 保存文件对话框
- 已嵌入 SailMark 图标
- 大文档只排版视口附近的段落，内存占用与“看得见的内容”相关，而不是整个文件大小

> 图片目前从本地文件加载；网络图片会显示提示。GIF 在编辑器内展示首帧，在 GitHub 或浏览器中可播放完整动画。

## 快速开始

1. 解压 `SailMark.zip`
2. 双击 `SailMark.exe`
3. 点击“打开”选择一个 `.md` 文件，或直接双击与 SailMark 关联的 Markdown 文件

> `SailMark.exe` 未进行代码签名，Windows SmartScreen 可能会提示。请选择“更多信息 → 仍要运行”。

## 快捷键

| 快捷键 | 功能 |
| --- | --- |
| `Ctrl+O` | 打开文件 |
| `Ctrl+N` | 新建空白文档 |
| `Ctrl+S` | 保存文件 |
| `Ctrl+Shift+S` | 另存为 |
| `Ctrl+W` | 关闭文件 |
| `Ctrl+F` | 查找 / 替换 |
| `Ctrl+C` | 渲染视图复制选中的纯文本；源码编辑时复制选中的原始 Markdown |
| `Ctrl+Z` | 撤销 |
| `Ctrl+Y` / `Ctrl+Shift+Z` | 重做 |
| `Ctrl+T` | 打开 / 关闭目录 |
| `Enter` | 查找下一个 / 替换当前（在替换框内） |
| `F3` / `Ctrl+G` | 查找下一个 |
| `PageUp` / `PageDown` | 向上 / 向下翻页 |
| `Home` / `End` | 跳到文档开头 / 结尾 |
| `Ctrl+Home` / `Ctrl+End` | 跳到文档开头 / 结尾 |
| `Ctrl+单击链接` | 用系统默认程序打开链接 |
| `Esc` | 完成当前编辑 / 关闭查找 / 关闭目录 |
| `Ctrl+Enter` | 完成当前编辑 |

## 从源码构建

需要 Go 1.24 或更高版本。在项目目录执行：

```bat
build_windows.bat
```

也可以手动执行：

```bat
set GOOS=windows
set GOARCH=amd64
set CGO_ENABLED=0
go build -trimpath -ldflags="-s -w -H=windowsgui" -o dist\SailMark\SailMark.exe .
```

## 项目结构

```text
app.go        应用状态、事件、编辑、查找替换与撤销重做逻辑
ui.go         菜单、查找替换栏、目录侧栏、文档视口、状态栏与对话框
render.go     Markdown 块渲染与就地编辑
markdown.go   Markdown 解析、块划分、搜索与替换映射
fonts.go      系统字体加载
dialog_*      原生文件选择对话框
openurl_*     系统默认浏览器 / 程序打开链接
```

## 打赏支持

<p align="center">
  <img src="./supportme.jpg" alt="自愿赠与，感谢支持！" width="300">
</p>

<p align="center"><strong>自愿赠与，感谢支持！</strong></p>

上方打赏码属于**资源赠与**性质，仅用于表达对 SailMark 开源工作的**自愿、无偿鼓励与支持**。

该赠与：

- **不构成任何商品、服务、订阅、授权或其他形式的对价**
- 不代表购买任何功能、版本、服务或商业权益
- 完全自愿，是否支持不影响 SailMark 的任何功能、授权与正常使用

感谢每一位使用、反馈和帮助改进 SailMark 的朋友。

## 许可证

本项目基于 [MIT License](./LICENSE) 开源。
