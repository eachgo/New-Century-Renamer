# 跨向更名器 New Century Renamer

> 让你找回世纪初管理文件的感觉。

> 英文名 **New Century Renamer**、中文名**跨向更名器**、命令名 `ncreamer` 说的是同一个程序：窗口标题和安装包用中英文名，命令行与可执行文件用 `ncreamer`（界面程序是 `ncreamer-gui`）。

> **一句话**：把「改名字」当成一条能反复走的流水线。十几条小规则随便串，
> 随时看得见每个文件会变成什么；**默认不动文件**，先预览、再执行、改坏了整批撤销。
>
> 大多数改名工具把你变成正则表达式工程师，这里不用。

[![Listed on Awesome MyGo](https://awesomemygo.dev/badge.svg)](https://awesomemygo.dev/apps/new-century-renamer)

![界面截图](docs/screenshot.png)

---

## 写在前面

这两年，CD 和磁带又回来了。

HI-FI 厂商开始出新的离线播放器，唱片店重新排队，有人开始把专辑一张张存进硬盘。我们忽然发现，当年那些被流媒体"优化"掉的东西——文件夹、专辑封面、一首一首整理好的曲目——原来是我们一直在想念的。

因为我们想回到那个**自己拥有音乐**的时代。

那个时代的音乐不是一串随时可能消失的链接，而是你硬盘上一个个具体的文件。你给它们建文件夹，起名字，按专辑、按年份、按心情排列。凌晨两点对着资源管理器，把 `track01.mp3` 改成真正的歌名——现在想来，那不叫麻烦，那叫拥有。

**跨向更名器**，就是为这种感觉而做的。

当然，它也不止于媒体文件。**它可以用来更名一切文件**：照片、文档、下载的压缩包、扫描件、课程资料、工作归档……任何一堆你想好好收起来的文件。而且，很方便。

---

## 它和别的改名软件不一样的地方

大多数改名工具把你变成一个正则表达式工程师。跨向更名器走的是另一条路：

**把"改名字"当成一条可以反复走的流水线。**

```
添加文件 → 加步骤 → 加步骤 → 加步骤 → 预览 → 执行 → 后悔了撤销
```

每一步只做一件小事——转拼音、提取专辑信息、把非法字符换成全角、加上序号——但步骤可以任意排列、任意组合，而且**你随时能看见每个文件最后会变成什么**。

最关键的一条：**默认不动文件**。所有操作先出预览，逐行告诉你原名和新名；点了执行才真的改；改完不满意，一条命令整批撤销。

---

## 功能列表

- [x] **批量更名**：拖进来多少文件都行，逐个文件显示原名 → 新名对照
- [x] **多步规则管道**：十几条小规则自由串联，顺序即逻辑；可以筛选/排除一部分文件单独处理（`filter` / `unfilter`），也可以只改文件名或只改扩展名（`scope`）
- [x] **读取文件自带的"名字"**：EPUB 的标题作者、MP3 的 ID3v2 标签、FLAC/OGG 的 Vorbis 注释、MP4/M4V/MOV 的 ilst、MKV/WebM 的 Matroska 标题、PDF 的 `/Title` `/Author`——文件名直接来自专辑、影片和书的元数据
- [x] **按 NFO 编号命名**：媒体文件夹里带着 `tvshow.nfo` / `movie.nfo` 时，按文件编号（`01`、`02` 或 `S01E05`）对到 NFO 里的那一集，用它的标题命名——元数据和编号的中间地带，编号对得上才敢改
- [x] **AI 按内容命名**：一个 `<AI:根据内容起个名字>` 变量，接任意 OpenAI 兼容接口，让它读完正文再给文件起名
- [x] **中文友好**：汉字转拼音、繁简互转（OpenCC）、假名转罗马音、全角半角处理
- [x] **非法字符改全角**：`/ \ : * ? " < > |` 不会粗暴删掉（删掉就丢信息了），而是换成 `／＼：＊？＂＜＞｜`
- [x] **CSV 清单即备份**：导出列表带每个文件的 sha256 指纹——文件名被改乱了，也能靠"内容没变"找回原名
- [x] **一键撤销**：操作日志按批次记录每一次改名（保留最近 20 批），`ncreamer undo` 退掉最新一批，可以逐批往回退；`-list` 看还有几批，`-steps N` 连退 N 批
- [x] **文件顺序可控**：列表可按名称/修改时间/大小排序，也可以直接拖动重排；每一行前面标着 `#1 #2 …`，模板里的 `<SEQ>` 取的就是这个号——"第几个"不再是个黑箱
- [x] **左栏钉选**：常用的那几条（比如"序号前缀"、"按 NFO 编号命名"）右键钉到顶部「常用」组，分组和类别色都不动，只是多一个自己排的入口
- [x] **单实例 + 外部文件入口**：再点一次图标是把已有窗口提到前面，不是开第二个；在资源管理器里双击、拖到图标上、走"打开方式"，文件都直接进列表
- [x] **执行前告知 AI 请求量**：有 AI 步骤时，执行按钮旁边写着"将调用 AI N 次"，等多久、花多少心里有数
- [x] **纯 64 位 / ARM 的现代重制**：没有 cgo，Windows/macOS 是便携包，Linux 另有 `.deb` / `.rpm`；交叉编译一份全平台通用（GUI 是原生界面，由程序自己在 GPU 上绘制，不依赖任何浏览器内核）
- [x] **EXIF 当变量用**：拍摄时间、机型既是 AI 起名的输入，也能直接写进模板——`<META:date>`、`<META:datetime>`、`<META:camera>`、`<META:year>` / `<META:month>` / `<META:day>`
- [x] **文件夹也能改名**：`ncreamer -dirs` 改的是**传入目录下的子目录**（传入目录本身不动，不展开内部文件），一次只处理一层，多层就分批或同时传入各层父目录（执行时按深度从深到浅排序）；GUI 右栏「添加文件夹」旁的下拉是同一个入口。文件夹和文件不能混在一批里——目录改名会让里面每一条路径失效

---

## 安装

Windows 和 macOS 提供便携包（解压即用，删掉即卸载）；Linux 除便携包外还提供 `.deb` / `.rpm`，装完会出现在应用菜单里。

### Windows

从 [Releases](https://github.com/eachgo/New-Century-Renamer/releases) 下载 `ncreamer-windows-amd64.zip`，解压后就是一个完整的便携包：

- `ncreamer-gui-windows-amd64.exe` —— 双击打开界面（改名叫 `跨向更名器.exe` 也行，界面不受影响）
- `ncreamer-windows-amd64.exe` —— 命令行版，适合写进批处理
- `README.md` / `CHANGELOG.md` —— 离线说明

也可以只下载需要的 exe 单独放。

> 便携包的 zip 目前只提供 `amd64`。ARM64 设备（如骁龙本）请单独下载
> `ncreamer-windows-arm64.exe` 与 `ncreamer-gui-windows-arm64.exe`。
> 删掉便携包目录不等于清空配置：设置、自定义流程与撤销日志都在系统配置目录
> （`%AppData%
creamer`），想彻底清干净要连它一起删。

### macOS / Linux（命令行）

一条命令装 CLI 到 `~/.local/bin`（不需要 root）：

```bash
curl -fsSL https://github.com/eachgo/New-Century-Renamer/releases/latest/download/install.sh | bash
```

`install.sh` 会按 `uname -s` / `uname -m` 挑对应的二进制，**并且用发布时生成的 `SHA256SUMS.txt` 校验**——下载坏了或者被中途替换过，脚本不会往下装。想先看看它做什么：

```bash
curl -fsSL https://github.com/eachgo/New-Century-Renamer/releases/latest/download/install.sh | less
```

不放心管道的话也可以手动来（按平台把 `darwin-arm64` 换成 `darwin-amd64` / `linux-amd64` / `linux-arm64`）：

```bash
mkdir -p ~/.local/bin
curl -LO https://github.com/eachgo/New-Century-Renamer/releases/latest/download/ncreamer-darwin-arm64
curl -LO https://github.com/eachgo/New-Century-Renamer/releases/latest/download/SHA256SUMS.txt
grep -E "[ *]ncreamer-darwin-arm64$" SHA256SUMS.txt | shasum -a 256 -c -   # Linux 上用 sha256sum -c -
chmod +x ncreamer-darwin-arm64 && mv ncreamer-darwin-arm64 ~/.local/bin/ncreamer
```

要装到系统目录，`PREFIX` 得传给 `sudo` 之后的那个 `bash`（写在 `sudo` 前面会被 `sudo` 吃掉，等于没设）：

```bash
curl -fsSL https://github.com/eachgo/New-Century-Renamer/releases/latest/download/install.sh | sudo PREFIX=/usr/local bash
```

装完如果提示找不到 `ncreamer`，把 `~/.local/bin` 加进 `PATH`：

```bash
export PATH="$HOME/.local/bin:$PATH"   # 写进 ~/.bashrc / ~/.zshrc 长期生效
```

### 图形界面（macOS / Linux）

macOS 发布的是 `.app` 包（解压后双击），Linux 发布的是带图标和 `.desktop` 的 `tar.gz`：

```bash
# macOS:Apple 芯片用 arm64,Intel Mac 用 amd64
curl -LO https://github.com/eachgo/New-Century-Renamer/releases/latest/download/ncreamer-gui-darwin-arm64.zip
unzip -q ncreamer-gui-darwin-arm64.zip
open ncreamer-gui.app
```

```bash
# Linux(x86_64 用 amd64,ARM64 用 arm64)
curl -LO https://github.com/eachgo/New-Century-Renamer/releases/latest/download/ncreamer-gui-linux-amd64.tar.gz
mkdir -p ncreamer-gui && tar xzf ncreamer-gui-linux-amd64.tar.gz -C ncreamer-gui
./ncreamer-gui/ncreamer-gui
```

Debian/Ubuntu 和 Fedora/openSUSE 也可以直接装包，装完从应用菜单启动：

```bash
sudo apt install ./ncreamer-gui_*_amd64.deb          # Debian / Ubuntu
sudo dnf install ./ncreamer-gui-*-1.amd64.rpm        # Fedora / openSUSE(RPM)
sudo zypper install ./ncreamer-gui-*-1.amd64.rpm     # openSUSE(zypper)
```

> macOS 上没签名没公证，首次打开会被 Gatekeeper 拦一下：右键点图标 → 打开，或者到"系统设置 → 隐私与安全性"里放行一次。

界面是程序自己在 GPU 上画的（纯 Go，没有 cgo），**不需要装浏览器内核、也不需要 WebKitGTK**。运行时它通过 `purego` 动态加载系统基础库：Linux 上是 `libepoxy` / `libEGL` / `libpango` / `libX11`（桌面发行版通常已经装好，最小化安装可能需要补 `libegl1 libepoxy0 libpango-1.0-0 libx11-6`），并且需要一个图形会话（X11 或 Wayland）。纯命令行的服务器上请用 CLI 版。

> **配置和日志放在哪**：GUI 的设置与自定义流程、撤销日志都写在系统用户配置目录（Windows `%AppData%\ncreamer`、macOS `~/Library/Application Support/ncreamer`、Linux `~/.config/ncreamer`），所以程序装在只读目录（`/opt`、`.app`、`Program Files`）也能正常保存。CLI 默认把撤销日志写在当前目录的 `.ncreamer-journal.json`，用 `-journal` 可以改到别处；它不读 GUI 的设置。

### 从源码构建

需要 Go 1.22 以上（`gui/` 里要求 1.27，老版本 Go 会经 `GOTOOLCHAIN=auto` 自动下载工具链）。

```bash
git clone https://github.com/eachgo/New-Century-Renamer && cd New-Century-Renamer
```

具体构建命令见后面的[构建](#构建)一节。

> 命令行程序叫 `ncreamer`，界面程序叫 `ncreamer-gui`。
> Go 模块名是 `ncreamer`，GitHub 仓库名是 `New-Century-Renamer`——项目原来叫 `reamer`，重名风险太大，改名时一并处理了。

---

## 使用方法

### 图形界面

三栏：左边是**功能目录**，中间是**任务步骤**，右边是**文件列表**。

界面配色从一个种子色推导出来（matugen 思路：只挑一个主色，整套颜色由它在 OKLCH 里自动生成）。按 Material 3 的"海拔"分层，但做成"基底 + 浮起卡片"：顶栏、底栏、左边功能栏，以及卡片四周的留白，都是同一层**基底**色；**任务步骤**和**文件列表**是浮在这层基底上的两块圆角卡片，中间和四周露出基底。其中任务步骤是更高的一层（更白、投影更明显），文件列表低一阶——一眼就能分出"这是核心工作区、那是结果区、其余是底板"。暗色下同理反过来：基底最暗，卡片一层层往上亮，模拟光照高度。设置里的"配色预览"能直接看到这套基底/中栏/右栏/卡片四档颜色。

按钮按"这个动作管的是什么"分成两拨，不混在一起：**对文件列表的操作**（添加文件、导出清单、清空列表、AI 预览）摆在右栏顶部，除「预览（AI 联网命名）」是实心主按钮外，其余用浅填充/镂空这种次要样式；**对整个软件的操作**（执行更名、撤销上次）放在窗口右下角的固定状态栏里，「执行更名」是主色实心主按钮，「撤销上次」是次要的镂空按钮。一屏之内只有两颗实心主按钮：右栏的「预览（AI 联网命名）」和底栏的「执行更名」——前者算名字，后者动磁盘。

"清空列表""删除"这类危险动作平时和普通镂空按钮长得一样，只在鼠标压上去时泛出错误色；点下去还要再确认一次，那一次才是实心红。危险该在"手要落下去"的那一刻才显现，常驻红框喊得比当前要做的事还响。

底部的状态栏横贯整窗、始终可见：左边一行是状态与警示文字（"N 个将更名""M 个有问题"、正在等模型的秒数），右边是主操作按钮。

1. 把文件或文件夹拖进来（也可以点「添加文件…」或「添加文件夹…」）。**拖入一个文件夹只加入它直接里面的文件**，子文件夹会跳过并在状态行里计数——要连子目录一起处理，用命令行加 `-recursive`；
2. 在左边点功能，它会在中间变成一步——「文件名转拼音」「用标题命名」「追加序号」……想加几步加几步；
3. 点中某一步改它的参数，右边的列表**实时**跟着变，每个文件一行：原名 → 新名；
4. 看着对了，点右下角的「执行更名」；
5. 万一不对，点右下角的「撤销上次」。

常用快捷键：`Ctrl+O` 添加文件 · `Ctrl+Enter` 执行更名 · `Ctrl+Z` 撤销上次 · `Ctrl+D` 复制步骤 · `Alt+↑↓` 上下移动步骤 · `Ctrl+,` 设置 · `F1` 帮助。macOS 上这些 `Ctrl` 都是 `⌘`。

几个不显眼但有用的地方：

- **按文件夹拖入时，列表自动分组、分组头吸顶**：整个文件夹拖进来，这一批文件会收在以文件夹名命名的分组头下面；单独拖入的文件各占一行、不分组。文件成百上千往下拉时，当前所处的文件夹名会**固定在列表顶部**不消失，滚到下一个文件夹时新的文件夹名把它顶上去——永远知道"现在这堆文件在哪个文件夹"。跟资源管理器的树状视图一个意思；
- **文件可以最先加，步骤也可以最先加**，顺序不设教条；
- 步骤行可以 **Ctrl+点击多选**、拖动整组重排；标题行的"多选"按钮打开后，每行编号前面出现一个勾选框（`[ ] 1. 操作名`），触摸屏上也能点；批量条上还有"全选 / 反选 / 全不选"；
- 参数有问题或目标冲突时，**红字原因直接写在文件卡片上**，不会只说一句"失败"；
- 只有 AI 那一步需要你显式点"预览"（因为它要联网、要花钱），其余步骤都是即时预览；
- 同一时间只允许开一个窗口——两个实例会互相覆盖操作日志；
- 撤销日志里有多批时，底栏「撤销上次」旁边会多一颗「历史（N 批）」：点开是最近可撤销的批次列表，点任意一行就一次退到那一批；
- 删掉一步后那条「撤回」和底栏的「撤销上次」不是一回事：前者只把**步骤**放回列表，后者把**磁盘上的文件名**退回去。

### 命令行

```bash
# 预览（默认，绝不改文件）
ncreamer -r pinyin -r sanitize 某目录/

# 用专辑标签重命名，非法字符自动转全角
ncreamer -r 'template=<META:artist> - <META:title><.EXT>' -r 'seq=1,2' -r sanitize 音乐/

# 确认无误，加 -apply 才真的执行
ncreamer -apply -r pinyin 某目录/

# 后悔了（逐批退：每按一次退掉最新的一批）
ncreamer undo -journal .ncreamer-journal.json

# 看看还有几批可退，或者一次连退 3 批
ncreamer undo -journal .ncreamer-journal.json -list
ncreamer undo -journal .ncreamer-journal.json -steps 3

# 改这个目录下的子目录名（传入目录本身不动，不展开内部文件）
ncreamer -dirs -r case=lower 相册根目录/

# 递归处理子目录里的文件（与 -dirs 互斥）
ncreamer -recursive -r pinyin 某目录/

# 给脚本用：结构化输出（plan / summary / errors）
ncreamer -json -apply -r pinyin 某目录/
ncreamer import -json list.csv
```

选项写在文件路径前后都可以（如 `ncreamer 某目录/ -r pinyin`）；文件名本身以 `-` 开头时，用 `--` 结束选项。无法识别的选项会直接报错并以非零码退出，不会被当成文件名静默忽略。

`-p 预设.json` 读进来的规则**总是排在所有 `-r` 之后**（先 `-r`、后预设），所以想让预设先跑，就把它写成 `-r`，或把 `-r` 的部分并进预设文件。

输出的样子：

```
* 音乐/track01.mp3  =>  Awich - THE UNION01.mp3
* 音乐/track02.mp3  =>  Awich - THE UNION02.mp3
! 音乐/track03.mp3  =>  同一个名字.mp3
    错误：新名字与其他 1 个文件相同，批量执行会互相覆盖
3 个文件，2 个将更名，1 个有问题
（预览模式，加 -apply 执行）
```

`*` 是会改的，`!` 是不会改的。**预览里标了错的文件，执行时会被跳过**，其余逐个执行。

### 规则一览

规则按 `-r` 出现的顺序依次应用，可以重复用同一个规则。

| 规则 | 作用 | 例子 |
|---|---|---|
| `template=T` | 用模板重建文件名，T 里可用变量 | `template=<META:artist> - <META:title><.EXT>` |
| `replace=OLD,NEW[,regex]` | 替换；带 `regex` 时 OLD 是正则，NEW 可用 `$1`（字面 `$` 写 `$$`）；参数里的 `,` 和 `\` 用 `\` 转义 | `replace=（,(` |
| `seq=START[,WIDTH[,STEP]]` | 追加序号，按宽度补零；也支持键值写法 `seq=start:1,width:2,step:1`，另有 `base:digit\|letter`（数字/字母编号）、`case:upper\|lower`（字母大小写）、`group:none\|ext\|dir`（不分组 / 按扩展名 / 按文件夹重新计数）、`tpl:……`（自定义拼法，其中 `<N>` 是序号文本）。位置写法与键值写法**互斥**，以参数里是否含冒号区分；`num` 是它的别名 | `seq=1,2` → `01`、`02`；`seq=tpl:第<N>话` → `第01话` |
| `nfo[=T][,file=P]` | **按 `.nfo` 编号命名**：用文件名开头的编号（`01`）或 `SxxExx` 去 NFO 里找对应那一集，取它的标题。默认读同文件夹的 `.nfo`，加 `file=P` 可指定某个 NFO（含完整路径）。T 可写 `<NFO:title>` `<NFO:showtitle>` `<NFO:year>` `<NFO:season>` `<NFO:episode>` 或组合变量 `<NFOName>`；省略 T 时默认 `剧名 - S01E01 - 标题`（电影为 `标题 (年份)`）。**编号在 NFO 里找不到就报错跳过，绝不猜** | `nfo` → `Severance - S01E01 - Good News About Hell.mkv` |
| `pinyin` | 汉字转拼音，全角字母数字转半角 | `张三丰.txt` → `zhangsanfeng.txt` |
| `sanitize` | Windows 保留字符转全角，去控制符/首尾空格/结尾点 | `a:b` → `a：b` |
| `cc=s2t` / `cc=t2s` | 繁简互转（OpenCC 词典） | `蓝莲花` → `藍蓮花` |
| `romaji` | 假名转罗马音，处理拗音/促音/长音 | `るろうに剣心` → `rurounikenshin` |
| `case=upper\|lower\|title` | 大小写 | `the union` → `THE UNION` |
| `insert=POS,TEXT` | 在 POS 处插入；POS 从 0 开始，负数从末尾数；`insert=end,TEXT` 插在扩展名之前 | `insert=0,[合集] ` → `[合集] a.mp3` |
| `delete=POS,LEN` | 删除字符；POS 从 0 开始，负数从末尾数 | `delete=0,3` → 去掉前三个字符 |
| `truncate=MAXLEN` | 截断文件名（不含扩展名） | `truncate=40` |
| `ext=NEWEXT` | 改扩展名，留空则去掉扩展名 | `ext=txt` → `a.mp3` 变 `a.txt` |
| `filter=模式[,invert]` / `unfilter` | 只让名字匹配通配符的文件走后面的步骤（加 `invert` 反向）。匹配的是**前面步骤改过之后的当前名**，不是磁盘上的原名 | `filter=*.mp3` |
| `scope=name\|ext\|all` | 后面的步骤只作用于文件名、只作用于扩展名，或复位为完整文件名 | `scope=ext` 后 `case=upper` 只改扩展名 |

> `replace` 带 `regex` 时，替换模板里的 `$1`、`${1}` 是捕获组引用；要写字面的 `$` 必须写成 `$$`（Go `ReplaceAllString` 的语义），否则 `$` 后面的字符会被当成组名一起吞掉。

单条规则也可以直接加前缀只作用于部分文件，写法是 `if:模式>>规则`。它**只作用于紧随其后的那一条规则**，不像 `filter` 那样影响后面所有步骤：

```bash
ncreamer -r 'if:*.mp3>>pinyin' 某目录/    # 只有 mp3 转拼音，其他文件原样通过
```

### 变量

在 `template` 和 `replace` 的 NEW 里展开：

| 变量 | 展开成 |
|---|---|
| `<NAME>` / `<SELF>` | 当前文件名（不含扩展名） |
| `<EXT>` | 扩展名，**不带点**（`mp3`） |
| `<.EXT>` | 扩展名，**带点**（`.mp3`） |
| `<DIR>` / `<PARENT>` | 所在文件夹名（仅最后一级，不含路径；更名器不移动文件） |
| `<CRC32>` | 文件内容 CRC32（8 位十六进制） |
| `<SIZE>` | 文件大小（字节数） |
| `<DATE>` / `<TIME>` | 文件修改日期 `YYYY-MM-DD` / 时间 `HH-MM-SS` |
| `<Y>` / `<M>` / `<D>` / `<H>` / `<TM>` / `<S>` | 修改日期的年 / 月 / 日 / 时 / 分 / 秒 |
| `<CDATE>` / `<CTIME>` / `<CY>` / `<CM>` / `<CD>` / `<CH>` / `<CTM>` / `<CS>` | 同上，但取**当前时间** |
| `<R>` | 8 位随机字母数字（用于避免重名） |
| `<SEQ>` | 当前文件在处理队列里的行号（`#N` 那个号），与 `seq` 规则无关 |
| `<Pinyin:NAME>` | 变量内容转拼音 |
| `<META:title>`、`<META:author>`、`<META:album>`…… | 从 EPUB / MP3 / FLAC / OGG / MP4 / MKV / PDF 里读到的元数据 |
| `<META:date>` | 日期 `YYYY-MM-DD`：目前来自图片 EXIF 拍摄日与 MKV 的 `DateUTC`（音乐 / EPUB / PDF 暂不产出 `date`） |
| `<META:datetime>` | 拍摄时间 `YYYY-MM-DD_HH-MM-SS`（不含冒号，Windows 文件名允许） |
| `<META:camera>` / `<META:model>` / `<META:make>` | 图片 EXIF 的机型 / 厂商 |
| `<META:year>`、`<META:month>`、`<META:day>` | 从拍摄日期拆出的年 / 月 / 日 |
| `<NFO:title>`、`<NFO:showtitle>`、`<NFO:year>`、`<NFO:season>`、`<NFO:episode>`、`<NFOName>` | **仅供 `nfo` 规则的模板**：同文件夹 `.nfo` 里与当前文件编号对应那一集的标题/剧名/年份等 |
| `<AI:指示>` | 调用 AI 按指示生成名字片段 |

元数据全部为空时，模板会**保持原名**，不会产出 `" - .ext"` 这种残骸。

`<SEQ>`（队列行号）与 `seq` 规则里的 `<N>`（序号文本）不是一回事：前者是"这个文件在列表里排第几"，后者是"这一步发出来的编号"，分组计数、起始值、步长都只影响后者。

### AI 命名

**这是本地小模型最擅长的活，也是这个功能存在的理由。**

看文件名的机器只能猜；看内容的机器才叫得出名字。7B、9B 这一档的本地模型做不了写代码那种硬活,但"读一段文字、起一个标题"恰恰是它们做得好、而且不需要大模型的事:

- **PDF** —— 读文本层。中文 PDF 大多是 Type0/Identity-H 嵌入式字体,名字是一串 CID 码,我们按字体自带的 ToUnicode 表还原成正常汉字,标题页、目录、正文都读得到(不需要 OCR,也不需要联网);
- **EPUB** —— 读正文 XHTML 和版权页,作者、出版社、版次都出来了;
- **压缩包** —— 读内部文件列表,一堆 `IMG_0342.JPG` 也能认出是"2024 春 京都行";包里带的小说明文件(`.txt` / `.nfo`)也会捎上一段;
- **纯文本 / Markdown / 字幕** —— 直接读前若干字;
- **图片** —— 读 EXIF:拍摄时间、机型,不用再对着文件夹猜;
- **音视频 / 电子书** —— 顺带带上容器里的 title / artist / album / author；MKV/WebM 读 Matroska 的标题和封装工具（很多压制包标题里就写着发布组和分辨率）；同文件夹有 `.nfo` 时也会把 NFO 的剧名/标题捎给模型。

读不出文字的场合(PDF 是扫描件、压缩包加过密)会老实说"没有可用文本",只给文件名和大小——**宁可少给,也不编**。

**隐私优先，连得上才连。** AI 那一步可以指向任意 OpenAI 兼容接口，包括你自己机器上跑的 Ollama / llama.cpp / LM Studio：

```bash
# 全本地，一个字节都不出网
export NCREAMER_AI_BASE=http://127.0.0.1:11434/v1
export NCREAMER_AI_MODEL=qwen2.5:7b
ncreamer -r 'template=<AI:根据内容起一个简短描述性文件名>_<SEQ><.EXT>' -r sanitize 笔记/
```

环境变量一共这几个：

| 变量 | 作用 |
|---|---|
| `NCREAMER_AI_BASE` | 接口地址。指向 `localhost` / `127.0.0.1` / `::1` 时 Key 可留空（本地推理服务通常不校验鉴权）；**远程地址必须填 Key** |
| `NCREAMER_AI_KEY` | API Key。远程必填，本地回环可留空 |
| `NCREAMER_AI_MODEL` | 模型名 |
| `NCREAMER_AI_TIMEOUT` | 等待秒数，默认 300 |
| `NCREAMER_AI_CONCURRENCY` | 并发路数，默认 4 |
| `NCREAMER_AI_VISION` | 设为 `1` 时把图片本身发给模型（见下） |

**"默认留在家里"要说准确。** 零配置时**不会发任何请求**——没配地址和 Key，AI 步骤直接报"未设置"。只填 Key 而不设 `NCREAMER_AI_BASE` 时，默认连的是 `https://api.openai.com/v1`、模型 `gpt-4o-mini`：那已经出网了。要全本地，必须显式把 `BASE` 设成本机地址。

CLI **不读 GUI 的设置**；GUI 里填的接口地址 / Key / 模型只在 GUI 内优先于环境变量。两端各用各的配置，也各用各的撤销日志。

本地小模型读完一整份 PDF 再起名，慢起来要一两分钟是常事。默认给足 **300 秒**（5 分钟）的等待时间；跑更慢的模型（比如 32B、或在低速机器上）可以调长：

```bash
export NCREAMER_AI_TIMEOUT=600   # 单位：秒
```

一次处理很多文件时，这些 AI 请求是**并发发出**的（默认 4 路），不必一个个排队等：

```bash
export NCREAMER_AI_CONCURRENCY=4   # 一次同时问几个；小模型跑不动就调小（比如 1~2）
```

**缓存是进程级的。** 成功的回答会按 `(路径, 大小, 修改时间, 指示, 接口, 模型, 系统提示词, 视觉开关)` 记在内存里（上限 2048 条，超出按最久未用淘汰），**不落盘、退出即清空**。所以 GUI 里改个下游步骤（序号、清洗）再预览，同一批文件不会重新问模型；右栏的「重新生成」可以手动清掉缓存重来。CLI 每次运行都是新进程，**不复用**任何缓存。失败与取消不缓存，服务器抖一下之后同一个文件能重试。

**图片视觉输入默认关闭。** 默认只把 EXIF（拍摄时间、机型）当文本交给模型。开启视觉（GUI 设置里勾选，或 `NCREAMER_AI_VISION=1`）后，`jpg/jpeg/png/webp` 会等比缩到长边 ≤1024 像素、编成 ≤200KB 的 JPEG，以 `image_url` 随请求一起发出；解不开的图静默退回纯文字。纯文本模型收到图片会返回 400，所以只在使用支持视觉的模型时打开。

**失败会中止本批，不会自动重试。** 401/403/429、5xx、超时、连不上——这些都被当作"服务器这一批不能用"的致命错误：正在排队的请求直接放弃，这一批到此为止，已算出的名字仍然可用。逐文件的空回答、内容读不出这类问题只影响那一个文件。

> AI 是唯一会联网的步骤。CLI 的**预览**同样会发起 AI 请求（只是不改盘），所以预览一个带 `<AI:…>` 的目录时，模型是真的被调用了。

### 按 NFO 编号命名：元数据和编号之间的那一步

从碟片或整季压制里扒下来的文件夹，常常长这样：

```
01.mkv   02.mkv   03.mkv      ← 文件名里只有编号
tvshow.nfo                    ← 剧名、年份，以及每一集的标题
```

这种文件光靠"读元数据"改不了名——MKV 容器里没写标题，`<META:title>` 是空的；但同文件夹的 `.nfo` 明明知道每一集叫什么。把它们连起来的，是文件名里的**编号**。

`nfo` 规则就是这么做的：读同文件夹的 `.nfo`，用文件开头的编号（`01`）或 `SxxExx` 去找到对应那一集，用它的标题命名：

```bash
ncreamer -r 'nfo' 某剧目录/          # → Severance - S01E01 - Good News About Hell.mkv
ncreamer -r 'nfo=<NFO:showtitle> 第<NFO:episode>集 - <NFO:title><.EXT>' 某剧目录/
```

默认读当前文件所在文件夹里的 `.nfo`；如果 NFO 在别处、或一个 NFO 要同时管多个文件夹，用 `file=` 指定它（完整路径，Windows 反斜杠照写）：

```bash
ncreamer -r 'nfo=file=D:\TV\Severance\tvshow.nfo' 某目录/
```

它有个刻意的"死板"之处：**编号对不上就报错，绝不去猜。** 如果 NFO 里有分集标题、而某个文件的编号在 NFO 里找不到（比如 `09.mkv` 但 NFO 只到第 5 集），这个文件会被标成"有问题"并原样跳过——因为编号是这套流程唯一的锚点，一旦编号本身是错的，任何"聪明"的兜底都会把某一集的标题安到另一集头上。**编号准确，是这个功能的前提**。

没有 NFO 的文件夹也能用 `<AI:…>` 结合 NFO 一起看：AI 那一步会把同文件夹 NFO 的剧名/标题一并交给模型。

### CSV 清单：改乱了也能找回来

```bash
ncreamer export -o list.csv 某目录/     # 导出：sha256 + 路径 + 原名 + 新名
# 在 Excel/编辑器里改 new_name 列，然后导回
ncreamer import list.csv               # 先预览
ncreamer import -apply list.csv        # 执行
```

表头固定四列：`sha256,dir,name,new_name`。`dir` 是相对导出时工作目录的路径，`name` 是当时的名字，`new_name` 留给你填。

关键在于那一列 sha256：**文件名改乱了，内容没变**，所以每个文件都能按指纹认领自己的原名，内容完全相同的多个文件也能各自对上号。这是独立于操作日志的第二条退路。要把一批文件改回原名：把 `name` 列整列复制到 `new_name` 列，再 `ncreamer import -apply list.csv`。

### 预设

一串规则存成 JSON 就能分享：

```json
{
  "rules": [
    "template=<META:author> - <META:title><.EXT>",
    "sanitize",
    "truncate=120"
  ]
}
```

```bash
ncreamer -p presets/book-meta.json 书库/
```

仓库里的 [`presets/`](presets/) 放了一些现成的：

| 预设 | 用途 |
|---|---|
| `book-meta.json` | 书库：`作者 - 标题` |
| `music-meta.json` | 音乐：`歌手 - 歌名` |
| `tv-nfo.json` | 剧集：按 NFO 编号命名（`剧名 - S01E01 - 标题`） |
| `photo-exif.json` | 照片：`拍摄日_机型_序号`（EXIF） |
| `download-clean.json` | 下载目录：繁转简 + 去括号类符号 + 截断 |

GUI 里排好的流程也能直接导出成同一形状：流程对话框里每张卡片右侧的「导出」。

### 运行边界与退出码

一些"到底会怎样"的细节，写在这里免得靠猜：

**执行不是原子的。** 预览里标错的文件会被跳过，其余逐个执行。中途某个文件失败（目标被占用、权限不足）只影响那一个；进程被杀或断电时，已经改过的文件由 `.partial` 增量日志兜底——下一次 `undo` 仍然退得回去。批内链式改名（`a→b` 同时 `b→c`）会被预检拒绝，不会出现"改到一半撞车"。

**撤销有边界。** 日志最多保留最近 20 批（固定上限，更早的会被丢弃）。每一条撤销前都会校验：原位没有被别的文件占住、改名后的文件还在、内容指纹没变——任一条不满足就跳过这一条并报出来，所以撤销允许部分成功。GUI 与 CLI 各用一本日志，互相看不见；要跨端撤销，用 `-journal` 指向同一份文件。

**CSV 清单**固定四列 `sha256,dir,name,new_name`，`dir` 相对导出时的工作目录。找回原名就把 `name` 列复制到 `new_name` 列，再 `ncreamer import -apply list.csv`。

**CLI 退出码**：`0` = 全部按计划完成；`1` = 有文件失败/跳过，或日志写失败；`2` = 选项或用法错误。`-json` 的顶层字段是 `applied`（这一轮是否动了磁盘）、`plan`（每个文件的原名/新名/问题）、`summary`（计数）、`errors`（整轮层面的错误）。

---

## 构建

Windows 上一行出全套（PowerShell）：

```powershell
.\build.ps1          # 当前平台：CLI + GUI（GUI 用 -H=windowsgui，双击无黑框）
.\build.ps1 -All     # 交叉编译 windows/linux/darwin 的 amd64+arm64 到 dist\
```

手工构建时，**GUI 的正式产物要用 `mygo build`**：它负责图标、版本信息、DPI 清单和打包，裸 `go build .` 出来的 exe 能跑，但缺这些，只适合临时调试。

```bash
go build -trimpath -ldflags "-s -w -X main.version=<版本号>" -o ncreamer ./cmd/ncreamer
cd gui && go tool mygo build -skip-installer -skip-dmg -o ../dist
```

推一个 tag（`v<版本号>`）会触发 Release 工作流，自动交叉编译并按上面的命名发布。**它创建的是草稿（`draft: true`）**，检查过产物之后需要手动在 GitHub 上 Publish。

## 测试

```bash
go test ./...                              # 规则引擎
cd gui && go test -skip '^TestE2E' .       # 界面无头测试
cd gui && go test -run TestE2E -v .        # 真实文件端到端
```

三条在任何机器上都能跑。端到端测试会真的建目录、真的改名、真的撤销，再逐个核对磁盘上的结果——其中包括 `the union.mp3` → `THE UNION.MP3` 这类大小写改名。它需要一份带音频/PDF 的素材目录，**没有时会当场生成最小夹具照常运行**，不再跳过。

Linux 上跑 GUI 测试前要先装中文字体，否则界面里所有中文都量成空位图，按像素断言的测试会读到"整块一种颜色"：

```bash
sudo apt install fonts-noto-cjk
```

## 路线图

已完成的新功能见上方的[功能列表](#功能列表)，未做的都在这里：

- 音频标签写入（目前只读不写）
- 设置页改进：AI 配置按已配置/未配置折叠、主色实时预览条

## 致谢

- 界面基于 [mygo](https://github.com/egoist/mygo)，纯 Go 无 cgo 的桌面框架——我们用它的原生 UI（自己绘制在 GPU 上，无 HTML/JS、不占用浏览器内核），所以启动快、内存开销小，也不必额外装浏览器运行时；
- 拼音 [go-pinyin](https://github.com/mozillazg/go-pinyin)，繁简 [OpenCC](https://github.com/longbridgeapp/opencc)，图标 [Flowbite](https://flowbite.com)(MIT)。

## 许可证

[MIT](LICENSE)。

改名操作只发生在本机磁盘上，不收集也不上报遥测；唯一的出网行为是你在 AI 步骤显式配置的接口请求。
