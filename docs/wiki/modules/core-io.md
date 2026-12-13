# 撤销日志 / CSV 清单 / 文件名检查（core/journal.go、core/csvlist.go、core/namecheck.go、core/regexerr.go）

## journal.go — 操作日志与整批撤销

### 职责

执行成功后写 JSON 日志（`{"time": RFC3339, "renames": [RenameOp...]}`，`core/journal.go:15-22`），撤销时逆序回放。这是改名操作的**第一退路**（第二退路是 CSV 的 sha256 指纹）。

### 写入

`WriteJournal`（`core/journal.go:20-22`）→ `writeJournalFile`（`:24-38`）：

- 写盘前 `MkdirAll` 父目录（默认日志落在用户配置目录，子目录可能不存在）；
- pipeline 只在**真有改名**时调用（`core/pipeline.go:558-565`）：全失败照写会覆盖上一批的撤销记录。

### 撤销

`UndoJournalReport`（`core/journal.go:114-156`）：

```mermaid
flowchart TB
    J["journal.json"] --> RD["json.Unmarshal"]
    RD --> LOOP{"逆序遍历 renames"}
    LOOP -- Applied!=true --> SKIP["跳过"]
    LOOP -- Applied --> RN["os.Rename(NewName → OldName)"]
    RN -- 失败 --> F["Failed += '新名字 (原因)'<br/>尽力而为：一个失败不停整批"]
    RN -- 成功 --> OK["Restored += 新名字；Applied=false"]
    OK & F --> W{"有撤销成功？"}
    W -- 是 --> WR["回写 journal（标记已撤销）：<br/>再点一次不会重放"]
    WR & W --> E{"还有 Failed？"}
    E -- 是 --> UE["UndoError{Done, Failed}：<br/>'已撤销 N 个，M 个失败：…'"]
    E -- 否 --> S["nil"]
```

关键点：

- **逆序回放**（`core/journal.go:125` 注释）：后改的先退，避免链式改名互相挡道。
- **回写 `Applied=false`**（`:147-151`）：幂等——再点一次"撤销上次"不会把已退回的文件重放一遍。
- **部分失败不静默**：`UndoError`（`:92-99`）精确报告撤到哪一步，返回给 GUI 逐行同步状态（`gui/main.go:4059` `undo`）。

### 辅助

`ReadJournalSummary`（`:46`）/ `JournalCount`（`:70`）：GUI 底栏"撤销上次 N 个文件"提示用。

## csvlist.go — CSV 清单即备份

### 职责与格式

CSV 四列：`sha256, dir, name, new_name`（含 UTF-8 BOM，Excel 友好）。README：文件名改乱了，内容没变，靠指纹认领原名。

### 导出

`ExportCSV`（`core/csvlist.go:40-60`）：对每个文件算 `FileSHA256`（`:25-38`，流式 sha256）后写一行；`bomWriter`（`:62`）负责 BOM。CLI 入口 `ncreamer export -o list.csv`（`cmd/ncreamer/main.go:66`）；GUI 入口 `exportCSV`（`gui/main.go:3107`）。

### 导入

`ImportCSV`（`core/csvlist.go:71-113`）→ `[]RenameOp` + errs，**走与主流程完全相同的 `preflight`**（`:111`）：

1. `trimBOM`（`:115`）剥掉**多层** BOM（编辑器重存常再加一层）；
2. 首行若是 `sha256` 表头则跳过；`FieldsPerRecord = 4` 严格列数；
3. 每行 `locateByFingerprint`（`:124-145`）认领文件：先试 `dir/name` 原位，不匹配则**遍历目录按指纹找**（内容相同的多个文件用 `claimed` 表保证一个指纹一次只认领一个）；
4. `new_name` 为空报错（留空不改名应与 `name` 相同）。

生成的 plan 之后同样可预览/`-apply`/撤销——与规则管道共用 `ApplyPlan`。

## namecheck.go — 文件名合法性

`CheckName(name)`（`core/namecheck.go:35`）是"这个名字能不能用"的**唯一权威**，预检（`preflight`）和执行（`ApplyPlanReport`）两处都调用：

- **Windows 保留设备名**（`:11-22`）：`CON`、`NUL`、`COM1-9`、`LPT1-9`……带扩展名同样保留（`CON.txt` 不行）；
- **非法字符**（`:25`）：`<>:"|?*`，路径分隔符 `\ /` 单独报（含义是"把文件挪过去"而不是"名字坏"）；
- **所有平台统一按 Windows 规则查**（`:29-32` 注释）：规则是超集，Linux/macOS 过得了这里也必然合法；而"Linux 预览正常、拷到 Windows 名字不可用"的批量比提前报错糟。

## regexerr.go — Go 正则错误中文化

`regexErrText`（`core/regexerr.go:20`）：Go 的正则编译错误是英文原话（"error parsing regexp: missing closing ]"），本函数按 `syntax.ErrorCode` 查 `regexErrHints`（`:59`）翻译成能照着改的中文，翻不出原样返回。仅用于 `replace=…,regex` 规则的解析期错误（`core/rules.go:285-291`）。

## 三条退路全景

```mermaid
flowchart LR
    A["执行更名"] --> B["退路 1：journal.json<br/>整批撤销（默认开）"]
    A --> C["退路 2：CSV 指纹清单<br/>手动导出，改乱后按 sha256 认领"]
    B & C --> D["退路 3：preflight 双层校验<br/>让'改到一半'根本不发生"]
```

## 源码锚点

- `core/journal.go:15`（journalFile）、`:20`（WriteJournal）、`:24`（writeJournalFile）、`:39`（JournalSummary）、`:46`（ReadJournalSummary）、`:70`（JournalCount）、`:84`（UndoReport）、`:92`（UndoError）、`:101`（UndoJournal）、`:114`（UndoJournalReport）
- `core/csvlist.go:25`（FileSHA256）、`:40`（ExportCSV）、`:62`（bomWriter）、`:71`（ImportCSV）、`:115`（trimBOM）、`:124`（locateByFingerprint）
- `core/namecheck.go:11`（windowsReserved）、`:25`（windowsIllegal）、`:35`（CheckName）
- `core/regexerr.go:20`（regexErrText）、`:59`（regexErrHints）
- 对应测试：`core/journal_test.go`、`core/replace_guard_test.go`、`core/namecheck_test.go`、`core/regexerr_test.go`、`gui/e2e_test.go`（真实改名+撤销端到端）
