SailMark
========

SailMark 是一个使用 Gio 编写的轻量 Markdown 编辑器，交互方式接近 Typora：
打开文件后展示渲染后的 Markdown；双击某一内容块，该块会切换为显示
Markdown 源码的编辑状态；点击空白处、双击其他内容块或按 Esc 后自动恢复渲染。
单击内容块不会进入编辑状态，方便保留渲染后的内容。
在渲染视图中按住鼠标拖动可选择文本（可跨段落），按 Ctrl+C 以纯文本复制所选
文字，不包含 Markdown 标记与格式；单击空白处或按 Esc 取消选择。
双击进入源码编辑状态后，选中原始 Markdown 文本并按 Ctrl+C 复制，会保留
Markdown 标记与格式。

顶部菜单仅包含：
  打开文件     Ctrl+O
  新建空白文档 Ctrl+N
  保存文件     Ctrl+S
  另存为       Ctrl+Shift+S
  关闭文件     Ctrl+W
  查找         Ctrl+F
  复制选中文本 Ctrl+C
  撤销 / 重做  Ctrl+Z / Ctrl+Y（或 Ctrl+Shift+Z）
  目录         Ctrl+T

查找栏支持查找与替换，按 Enter 跳到下一个结果或替换当前匹配，也可点击
“上一个/下一个”“替换”“全部替换”；F3 或 Ctrl+G 跳到下一个结果，按 Esc
关闭查找栏。查找结果会实时高亮并自动滚动到当前匹配位置。

在渲染视图中：
  - 拖动可选择文本，Ctrl+C 复制纯文本，单击空白处或按 Esc 取消选择；
  - Ctrl+单击链接可用系统默认浏览器或程序打开；
  - 点击任务列表前的复选框可切换完成状态；
  - 右侧滚动条可点击轨道跳转或拖动滑块；
  - PageUp / PageDown 翻页，Home / End 或 Ctrl+Home / Ctrl+End 跳到首尾。

点击菜单“目录”或按 Ctrl+T 可在左侧打开文档大纲：按层级缩进展示文档全部
标题，点击标题即可跳转到对应位置；滚动文档时当前章节的标题会自动高亮，目录
列表也会自动滚动到该标题，长篇文档不必再手动找位置。
按 Esc 或点击侧栏上的 × 关闭目录。

编辑内容块时：
  - 直接输入即可修改 Markdown 源码；
  - 选中文本后按 Ctrl+C 可复制原始 Markdown，保留标记与格式；
  - 点击空白处、双击另一段内容或按 Esc，当前内容自动渲染；
  - 按 Esc 或 Ctrl+Enter 完成编辑。

文件保存时会保留原文件使用的换行风格（LF 或 CRLF）。关闭有未保存更改的文件或
窗口时，SailMark 会询问是否保存。文档级撤销 / 重做覆盖段落编辑、任务勾选与替换。

运行环境
--------
Windows 10/11 x64。直接双击 SailMark.exe，无需安装。
程序会使用 Windows 自带的“微软雅黑”与 Consolas 字体。
支持本地 PNG / JPEG / GIF 图片；GIF 在编辑器内显示首帧。
支持 mermaid 流程图代码块（flowchart/graph 方向、[]/()/{} 节点、--> 连线、& 分支、<br> 换行）。
长篇文档只排版视口附近的段落，内存占用取决于当前可见的内容，而不是整个
文件的大小；打开几十万字的文档也不会再占用上 GB 内存。

从源码构建
----------
需要 Go 1.24 或更高版本。在项目目录执行：

  build_windows.bat

或手动执行：

  set GOOS=windows
  set GOARCH=amd64
  set CGO_ENABLED=0
  go build -trimpath -ldflags="-s -w -H=windowsgui" -o dist\SailMark\SailMark.exe .

项目结构
--------
  app.go      应用状态、事件、编辑与查找逻辑
  ui.go       菜单、查找栏、目录侧栏、文档视口、状态栏与对话框
  render.go   Markdown 块渲染与可直接编辑的文本块
  markdown.go Markdown 解析、块划分与搜索纯文本
  fonts.go    系统字体加载
  dialog_*    原生文件选择对话框
