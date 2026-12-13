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
- [x] **一键撤销**：操作日志按批次记录每一次改名（默认保留最近 20 批），`ncreamer undo` 退掉最新一批，可以逐批一直退回；`-list` 看还有几批，`-steps N` 连退 N 批
- [x] **文件顺序可控**：列表可按名称/修改时间/大小排序，也可以直接拖动重排；每一行前面标着 `#1 #2 …`，模板里的 `<SEQ>` 取的就是这个号——"第几个"不再是个黑箱
- [x] **左栏钉选**：常用的那几条（比如"序号前缀"、"按 NFO 编号命名"）右键钉到顶部「常用」组，分组和类别色都不动，只是多一个自己排的入口
- [x] **单实例 + 外部文件入口**：再点一次图标是把已有窗口提到前面，不是开第二个；在资源管理器里双击、拖到图标上、走"打开方式"，文件都直接进列表
- [x] **执行前告知 AI 请求量**：有 AI 步骤时，执行按钮旁边写着"将调用 AI N 次"，等多久、花多少心里有数
- [x] **纯 64 位 / ARM 的现代重制**：没有 cgo，Windows/macOS 是便携包，Linux 另有 `.deb` / `.rpm`；交叉编译一份全平台通用（GUI 是原生界面，由程序自己在 GPU 上绘制，不依赖任何浏览器内核）
- [x] **EXIF 当变量用**：拍摄时间、机型既是 AI 起名的输入，也能直接写进模板——`<META:date>`、`<META:datetime>`、`<META:camera>`、`<META:year>` / `<META:month>` / `<META:day>`
- [x] **文件夹本身也能改名**：`ncreamer -dirs` 把目录当改名对象（不展开里面的文件），嵌套目录从深到浅执行；GUI 右栏「添加文件夹」旁的下拉是同一个入口。文件夹和文件不能混在一批里——目录改名会让里面每一条路径失效
- [ ] 音频标签写入（目前只读不写）

---

## 安装

Windows 和 macOS 提供便携包（解压即用，删掉即卸载）；Linux 除便携包外还提供 `.deb` / `.rpm`，装完会出现在应用菜单里。

### Windows

从 [Releases](https://github.com/eachgo/New-Century-Renamer/releases) 下载 `ncreamer-windows-amd64.zip`，解压后就是一个完整的便携包：

- `ncreamer-gui-windows-amd64.exe` —— 双击打开界面（改名叫 `跨向更名器.exe` 也行，界面不受影响）
- `ncreamer-windows-amd64.exe` —— 命令行版，适合写进批处理
- `README.md` / `CHANGELOG.md` —— 离线说明

也可以只下载需要的 exe 单独放。ARM 版（如骁龙本）把 `amd64` 换成 `arm64`。

### macOS / Linux（命令行）

一条命令装 CLI 到 `~/.local/bin`（不需要 root）：

```bash
curl -fsSL https://github.com/eachgo/New-Century-Renamer/releases/latest/download/install.sh | bash
```

`install.sh` 会按 `uname -s` / `uname -m` 挑对应的二进制，**并且用发布时生成的 `SHA256SUMS.txt` 校验**——下载坏了或者被中途替换过，脚本不会往下装。想先看看它做什么：

```bash
curl -fsSL https://github.com/eachgo/New-Century-Renamer/releases/latest/download/install.sh | less
```

不放心管道的话也可以手动来：

```bash
mkdir -p ~/.local/bin
curl -LO https://github.com/eachgo/New-Century-Renamer/releases/latest/download/ncreamer-darwin-arm64
curl -LO https://github.com/eachgo/New-Century-Renamer/releases/latest/download/SHA256SUMS.txt
grep -E "[ *]ncreamer-darwin-arm64$" SHA256SUMS.txt | shasum -a 256 -c -   # Linux 上用 sha256sum -c -
chmod +x ncreamer-darwin-arm64 && mv ncreamer-darwin-arm64 ~/.local/bin/ncreamer
```

要装到系统目录可以加 `PREFIX=/usr/local`（这时需要 `sudo` 运行安装脚本，或预先保证目录可写）。装完如果提示找不到 `ncreamer`，把 `~/.local/bin` 加进 `PATH`：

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
```

> macOS 上没签名没公证，首次打开会被 Gatekeeper 拦一下：右键点图标 → 打开，或者到"系统设置 → 隐私与安全性"里放行一次。

界面是程序自己在 GPU 上画的（纯 Go，没有 cgo），**不需要装浏览器内核、也不需要 WebKitGTK**。运行时它通过 `purego` 动态加载系统基础库：Linux 上是 `libepoxy` / `libEGL` / `libpango` / `libX11`（桌面发行版通常已经装好，最小化安装可能需要补 `libegl1 libepoxy0 libpango-1.0-0 libx11-6`），并且需要一个图形会话（X11 或 Wayland）。纯命令行的服务器上请用 CLI 版。

> **配置和日志放在哪**：GUI 的设置与自定义流程、撤销日志都写在系统用户配置目录（Windows `%AppData%\ncreamer`、macOS `~/Library/Application Support/ncreamer`、Linux `~/.config/ncreamer`），所以程序装在只读目录（`/opt`、`.app`、`Program Files`）也能正常保存。CLI 默认把撤销日志写在当前目录的 `.ncreamer-journal.json`，用 `-journal` 可以改到别处；它不读 GUI 的设置。

### 从源码构建

需要 Go 1.22 以上（`gui/` 里要求 1.27，老版本 Go 会经 `GOTOOLCHAIN=auto` 自动下载工具链）。

```bash
git clone https://github.com/eachgo/New-Century-Renamer && cd New-Century-Renamer
go build -o ncreamer ./cmd/ncreamer         # CLI
cd gui && go build .                        # GUI(纯 Go,无 cgo)
```

> 命令行程序叫 `ncreamer`，界面程序叫 `ncreamer-gui`。
> Go 模块名是 `ncreamer`，GitHub 仓库名是 `New-Century-Renamer`——项目原来叫 `reamer`，重名风险太大，改名时一并处理了。

或者用自带脚本一次出全套（Windows PowerShell）：

```powershell
.\build.ps1          # 只构建当前平台
.\build.ps1 -All     # 交叉编译 windows/linux/darwin × amd64/arm64 到 dist\
```

---

## 使用方法

### 图形界面

三栏：左边是**功能目录**，中间是**任务步骤**，右边是**文件列表**。

界面配色从一个种子色推导出来（matugen 思路：只挑一个主色，整套颜色由它在 OKLCH 里自动生成）。按 Material 3 的"海拔"分层，但做成"基底 + 浮起卡片"：顶栏、底栏、左边功能栏，以及卡片四周的留白，都是同一层**基底**色；**任务步骤**和**文件列表**是浮在这层基底上的两块圆角卡片，中间和四周露出基底。其中任务步骤是更高的一层（更白、投影更明显），文件列表低一阶——一眼就能分出"这是核心工作区、那是结果区、其余是底板"。暗色下同理反过来：基底最暗，卡片一层层往上亮，模拟光照高度。设置里的"配色预览"能直接看到这套基底/中栏/右栏/卡片四档颜色。

按钮按"这个动作管的是什么"分成两拨，不混在一起：**对文件列表的操作**（添加文件、导出清单、清空列表、AI 预览）摆在右栏顶部，用浅填充/镂空这种次要样式；**对整个软件的操作**（执行更名、撤销上次）放在窗口右下角的固定状态栏里，"执行更名"是整个程序唯一的主按钮（主色实心），"撤销上次"是次要的镂空按钮——一屏之内谁主谁次一眼分明。

"清空列表""删除"这类危险动作平时和普通镂空按钮长得一样，只在鼠标压上去时泛出错误色；点下去还要再确认一次，那一次才是实心红。危险该在"手要落下去"的那一刻才显现，常驻红框喊得比当前要做的事还响。

底部的状态栏横贯整窗、始终可见：左边一行是状态与警示文字（"N 个将更名""M 个有问题"、正在等模型的秒数），右边是主操作按钮。

1. 把文件或文件夹拖进来（也可以点"添加"）；
2. 在左边点功能，它会在中间变成一步——"转拼音""提取元数据""加序号"……想加几步加几步；
3. 点中某一步改它的参数，右边的列表**实时**跟着变，每个文件一行：原名 → 新名；
4. 看着对了，点右下角的执行；
5. 万一不对，点右下角的撤销。

几个不显眼但有用的地方：

- **按文件夹拖入时，列表自动分组、分组头吸顶**：整个文件夹拖进来，这一批文件会收在以文件夹名命名的分组头下面；单独拖入的文件各占一行、不分组。文件成百上千往下拉时，当前所处的文件夹名会**固定在列表顶部**不消失，滚到下一个文件夹时新的文件夹名把它顶上去——永远知道"现在这堆文件在哪个文件夹"。跟资源管理器的树状视图一个意思；
- **文件可以最先加，步骤也可以最先加**，顺序不设教条；
- 步骤行可以 **Ctrl+点击多选**、拖动整组重排；标题行的"多选"按钮打开后，每行编号前面出现一个勾选框（`[ ] 1. 操作名`），触摸屏上也能点；批量条上还有"全选 / 反选 / 全不选"；
- 参数有问题或目标冲突时，**红字原因直接写在文件卡片上**，不会只说一句"失败"；
- 只有 AI 那一步需要你显式点"预览"（因为它要联网、要花钱），其余步骤都是即时预览；
- 同一时间只允许开一个窗口——两个实例会互相覆盖操作日志。

### 命令行

```bash
# 预览（默认，绝不改文件）
ncreamer -r pinyin -r sanitize 某目录/

# 用专辑标签重命名，非法字符自动转全角
ncreamer -r 'template=<META:artist> - <META:title><.EXT>' -r 'seq=1,2' 音乐/

# 确认无误，加 -apply 才真的执行
ncreamer -apply -r pinyin 某目录/

# 后悔了（逐批退：每按一次退掉最新的一批）
ncreamer undo -journal .ncreamer-journal.json

# 看看还有几批可退，或者一次连退 3 批
ncreamer undo -journal .ncreamer-journal.json -list
ncreamer undo -journal .ncreamer-journal.json -steps 3

# 改文件夹本身的名字（不展开里面的文件；嵌套目录从深到浅）
ncreamer -dirs -r case=lower 相册根目录/

# 给脚本用：结构化输出（plan / summary / errors）
ncreamer -json -apply -r pinyin 某目录/
ncreamer import -json list.csv
```

选项写在文件路径前后都可以（如 `ncreamer 某目录/ -r pinyin`）；文件名本身以 `-` 开头时，用 `--` 结束选项。无法识别的选项会直接报错并以非零码退出，不会被当成文件名静默忽略。

输出的样子：

```
* 音乐/track01.mp3  =>  Awich - THE UNION01.mp3
* 音乐/track02.mp3  =>  Awich - THE UNION02.mp3
! 音乐/track03.mp3  =>  同一个名字.mp3
    错误: 新名字与其他 1 个文件相同,批量执行会互相覆盖
3 个文件, 2 个将更名, 1 个有问题
(预览模式, 加 -apply 执行)
```

`*` 是会改的，`!` 是不会改的——**预览里标了错的文件，执行时会被跳过，不会改一半**。

### 规则一览

规则按 `-r` 出现的顺序依次应用，可以重复用同一个规则。

| 规则 | 作用 | 例子 |
|---|---|---|
| `template=T` | 用模板重建文件名，T 里可用变量 | `template=<META:artist> - <META:title><.EXT>` |
| `replace=OLD,NEW[,regex]` | 替换；带 `regex` 时 OLD 是正则，NEW 可用 `$1`（字面 `$` 写 `$$`）；参数里的 `,` 和 `\` 用 `\` 转义 | `replace=（,(` |
| `seq=START[,WIDTH[,STEP]]` | 追加序号，按宽度补零；也支持键值写法 `seq=start:1,width:2,step:1`，另有 `base:letter`（字母编号）、`group:ext\|dir`（分组重新计数）、`tpl:……`（自定义拼法，其中 `<N>` 是序号文本） | `seq=1,2` → `01`、`02` |
| `nfo[=T][,file=P]` | **按 `.nfo` 编号命名**：用文件名开头的编号（`01`）或 `SxxExx` 去 NFO 里找对应那一集，取它的标题。默认读同文件夹的 `.nfo`，加 `file=P` 可指定某个 NFO（含完整路径）。T 可写 `<NFO:title>` `<NFO:showtitle>` `<NFO:year>` `<NFO:season>` `<NFO:episode>` 或组合变量 `<NFOName>`；省略 T 时默认 `剧名 - S01E01 - 标题`（电影为 `标题 (年份)`）。**编号在 NFO 里找不到就报错跳过，绝不猜** | `nfo` → `Severance - S01E01 - Good News About Hell.mkv` |
| `pinyin` | 汉字转拼音，全角字母数字转半角 | `张三丰.txt` → `zhangsanfeng.txt` |
| `sanitize` | Windows 保留字符转全角，去控制符/首尾空格/结尾点 | `a:b` → `a：b` |
| `cc=s2t` / `cc=t2s` | 繁简互转（OpenCC 词典） | `蓝莲花` → `藍蓮花` |
| `romaji` | 假名转罗马音，处理拗音/促音/长音 | `るろうに剣心` → `rurounikenshin` |
| `case=upper\|lower\|title` | 大小写 | `the union` → `THE UNION` |
| `insert=POS,TEXT` | 在 POS 处插入 | |
| `delete=POS,LEN` | 删除字符，负数 POS 从末尾数 | |
| `truncate=MAXLEN` | 截断文件名（不含扩展名） | |
| `ext=NEWEXT` | 改扩展名，留空则去掉扩展名 | |
| `filter=模式[,invert]` / `unfilter` | 只让名字匹配通配符的文件走后面的步骤（加 `invert` 反向） | `filter=*.mp3` |
| `scope=name\|ext` | 后面的步骤只作用于文件名或只作用于扩展名 | |

> `replace` 带 `regex` 时，替换模板里的 `$1`、`${1}` 是捕获组引用；要写字面的 `$` 必须写成 `$$`（Go `ReplaceAllString` 的语义），否则 `$` 后面的字符会被当成组名一起吞掉。

单条规则也可以直接加前缀只作用于部分文件，写法是 `if:模式>>规则`：

```bash
ncreamer -r 'if:*.mp3>>pinyin' 某目录/    # 只有 mp3 转拼音，其他文件原样通过
```

### 变量

在 `template` 和 `replace` 的 NEW 里展开：

| 变量 | 展开成 |
|---|---|
| `<NAME>` | 当前文件名（不含扩展名） |
| `<EXT>` / `<.EXT>` | 扩展名（带点） |
| `<DIR>` | 所在目录 |
| `<CRC32>` | 文件内容 CRC32 |
| `<SEQ>` | 当前文件在处理队列里的序号 |
| `<Pinyin:NAME>` | 变量内容转拼音 |
| `<META:title>`、`<META:author>`、`<META:album>`…… | 从 EPUB / MP3 / FLAC / OGG / MP4 / MKV / PDF 里读到的元数据 |
| `<META:date>` | 日期：音乐/书/文档取元数据，图片取 EXIF 拍摄日 `YYYY-MM-DD` |
| `<META:datetime>` | 拍摄时间 `YYYY-MM-DD_HH-MM-SS`（不含冒号，Windows 文件名允许） |
| `<META:camera>` / `<META:model>` / `<META:make>` | 图片 EXIF 的机型 / 厂商 |
| `<META:year>`、`<META:month>`、`<META:day>` | 从拍摄日期拆出的年 / 月 / 日 |
| `<NFO:title>`、`<NFO:showtitle>`、`<NFO:year>`、`<NFO:season>`、`<NFO:episode>`、`<NFOName>` | 仅供 `nfo` 规则：同文件夹 `.nfo` 里与当前文件编号对应那一集的标题/剧名/年份等 |
| `<AI:指示>` | 调用 AI 按指示生成名字片段 |

元数据全部为空时，模板会**保持原名**，不会产出 `" - .ext"` 这种残骸。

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

**隐私优先,连得上才连。** AI 那一步可以指向任意 OpenAI 兼容接口,包括你自己机器上跑的 Ollama / llama.cpp / LM Studio:

```bash
# 全本地,一个字节都不出网
export NCREAMER_AI_BASE=http://127.0.0.1:11434/v1
export NCREAMER_AI_MODEL=qwen2.5:7b
ncreamer -r 'template=<AI:根据内容起一个简短描述性文件名>_<SEQ><.EXT>' -r sanitize 笔记/
```

本地小模型读完一整份 PDF 再起名,慢起来要一两分钟是常事。默认给足 **300 秒**(5 分钟)的等待时间;跑更慢的模型(比如 32B、或在低速机器上)可以调长:

```bash
export NCREAMER_AI_TIMEOUT=600   # 单位:秒
```

一次处理很多文件时,这些 AI 请求是**并发发出**的(默认 4 路),不必一个个排队等:
```bash
export NCREAMER_AI_CONCURRENCY=4   # 一次同时问几个;小模型跑不动就调小(比如 1~2)
```

用远程 API 也行(GUI 设置里填,优先级高于环境变量),但**默认设计是把你家硬盘上的东西留在家里的机器上**。缓存只在**一次预览内**有效：同一次预览里重复用到同一条 AI 结果时会直接复用；但重新触发预览（包括改参数、排序、增删文件）都可能再次请求模型，必要时会再次上传文件内容。用远程 API 时要留意费用与上传边界。

> 这一步是唯一会联网的步骤；只有你显式点"预览"或运行命令行时才会请求模型。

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

关键在于那一列 sha256：**文件名改乱了，内容没变**，所以每个文件都能按指纹认领自己的原名，内容完全相同的多个文件也能各自对上号。这是独立于操作日志的第二条退路。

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

---

## 构建

```powershell
.\build.ps1          # 当前平台：CLI + GUI（GUI 用 -H=windowsgui，双击无黑框）
.\build.ps1 -All     # 交叉编译 windows/linux/darwin 的 amd64+arm64 到 dist\
```

手工等价：

```bash
go build -trimpath -ldflags "-s -w -X main.version=0.1.0" -o ncreamer ./cmd/ncreamer
cd gui && go build -trimpath -ldflags "-s -w -H=windowsgui" .
```

打 tag 推送（`v0.1.0`）会触发 Release 工作流，自动交叉编译并按上面的命名发布。

## 测试

```bash
go test ./...                              # 规则引擎
cd gui && go test -skip '^TestE2E' .       # 界面无头测试
cd gui && go test -run TestE2E -v .        # 真实文件端到端
```

前两条在任何机器上都能跑。端到端测试会真的建目录、真的改名、真的撤销，再逐个核对磁盘上的结果——其中包括 `the union.mp3` → `THE UNION.MP3` 这类大小写改名；它需要一份带音频/PDF 的素材目录，没有就自动跳过。

## 路线图

已完成的新功能见上方的[功能列表](#功能列表)，未做的都在这里：

- 音频标签写入（目前只读不写）
- 设置页改进：AI 配置按已配置/未配置折叠、主色实时预览条

## 致谢

- 界面基于 [mygo](https://github.com/egoist/mygo)，纯 Go 无 cgo 的桌面框架——我们用它的原生 UI（自己绘制在 GPU 上，无 HTML/JS、不占用浏览器内核），所以启动快、内存开销小，也不必额外装浏览器运行时；
- 拼音 [go-pinyin](https://github.com/mozillazg/go-pinyin)，繁简 [OpenCC](https://github.com/longbridgeapp/opencc)，图标 [Flowbite](https://flowbite.com)(MIT)。

## 许可证

[MIT](LICENSE)。

用这个软件改名是你自己的事：改名操作只发生在本机磁盘上，不会向任何服务器回报，也没有遥测。
