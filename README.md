# Hoppscotch 本地

MyPaste extension `com.mypaste.hoppscotch` (version `1.4.4`).

这个页面也列在 ⌘K 启动器里：输入 `>` 找到「Hoppscotch」即可打开。

设置窗口的一级菜单「Hoppscotch」，一个只在你自己机器上收发请求的 API 工作台。左边是工作区：方法、地址、查询参数、请求头、请求体（JSON / 表单 / 文本）与 Bearer、Basic 认证各占一页，集合可以建文件夹、收藏示例、把一次发送变成一条请求；右边是响应：状态、耗时、大小、响应头、正文，JSON 直接美化，代码与文档（HTML、SVG、图片、PDF 等）就显示在这一页，不再另开窗口，响应可以切到预览，也可以展开放大到整个工作区；「代码」把一次请求写成 cURL、Python、Go、Node.js 或 PHP，「文档」把请求、集合或整个工作区写成 Markdown，默认按排版预览，也能切回源文。失败时页面逐项说明失败发生在哪一步、哪个地址、什么原因。左右两半之间的分隔条可以拖动（双击回到默认宽度，宽度跟着会话保存）；窗口窄成侧边栏时左侧收进抽屉，右侧独占整页。环境变量写成 `{{变量}}`，发送前替换。

左侧工作区是一棵树：右键任意一行都有只属于这一类节点的菜单——请求给「打开 / 复制请求 / 重命名 / 删除」，文件夹给「在这里新建请求 / 重命名文件夹 / 删除文件夹」，集合给「新建请求 / 新建文件夹 / 重命名集合 / 删除集合」；工具栏的「复制」把当前已保存的请求复制一份（连同示例，名字加「副本」），草稿未保存时会先提示保存。点集合的名字，右半边直接打开这个集合的文档：它下面的每条请求都在，文件夹照原样分组；点一条请求就回到编辑器，这时「文档」给的是这一条请求的文档。

集合和历史的入口都在「导入 / 导出」：「导入」接受 Postman 集合并保留分组与变量，也接受「导出」复制出来的工作区备份；「导出」把全部集合、环境与历史拼成一份标记 `mypaste.hoppscotch.workspace` 的 JSON 复制到剪贴板（超过宿主一行的长度上限时先丢最旧的历史），再导入时按 ID 并回当前工作区，已有的不动、缺的补上，导入两次不会多出第二份。页面先是空白的，然后向自己的进程要回上次保存的工作区；在答复回来之前做的改动会和答复并合，不会因为载入而丢掉。已经存进集合的请求改完就自己保存，不用记着按 ⌘S；编辑器停在哪条请求（或哪份草稿）、哪一页、搜索框里是什么，都和工作区一起存下，所以用 ⌘D 把菜单分离成独立窗口、或者重新打开应用时，页面接着原来的位置。拆窗时正在编的请求也会一起过去：方法、地址、查询参数、请求头、请求体与表单各行，连同打开的那条已保存请求；认证、脚本与响应不跨越这一步，新窗口的认证留空，响应重新发送才有。

请求只由扩展自己的进程发出（本机直连，不经宿主的网络代理），WebSocket 一次调用走完连接、发送、收集与关闭，把整段记录带回来。请求头里写一行 `Host`，就让这个地址按指定的站点应答，等同 curl 的 `--header "Host: …"`：地址照旧写 IP，站点名写在那一行，同一个 IP 上的虚拟主机因此可以分开访问。工作区只保存在扩展的私有存储里，卸载即删除；没有账号、没有云端同步，也不连接 Hoppscotch 的任何服务。`entity.read` 是宿主要求菜单页文本输入必须声明的能力，扩展只读写自己的存储，不读取宿主的历史。

「脚本」页给每条请求两段 JavaScript。编辑框本身就在页上，点一下（或右上角的放大按钮）会把它抬成一个对话框大小的编辑器：同一段源码、同一套着色，左侧编辑、右侧是可切换的「运行环境」说明——脚本在哪里跑、`pm.*` 与 `console.*` 有哪些、怎么写断言、硬上限是多少、哪些能力没有；Esc 关闭，Tab 缩进，改动实时写回页上的那份。前置脚本在发送前跑，可以改方法、地址、查询参数、请求头与正文，也可以给环境变量赋值；后置脚本在响应回来后跑，读状态、响应头与正文，写环境变量，用 `pm.test` / `pm.expect` 断言语义。页面照着同一套词法着色（`pm.*`、`console.*`、字符串、数字、注释、关键字），边写边把源码送到自己的进程编译一次，出错时在编辑框下写着第几行第几列；编译失败不会拦住保存，发送前才拒绝。「后置脚本」跑完的结果回到响应的「脚本」页：每条断言通过或失败、日志、被改动的环境变量，有失败时这一页自己弹出来。脚本只在扩展的独立进程里跑在 goja 沙箱里——没有 `fetch`、`XMLHttpRequest`、`require`、`process`，也没有任何文件或剪贴板能力；每段脚本 16 KiB，单次运行 3 秒后打断，写变量最多 200 个；脚本改过的请求照样要过地址与请求头的全部检查。

The Hoppscotch tab of the settings window is a local-only API workbench. The left half builds the request — method, URL, query parameters, headers, body, and Bearer / Basic authentication, one page each — over a tree of collections with folders, saved examples, and history; the right half shows the response's status, time, size, headers and body, with JSON prettified, code and documents (HTML, SVG, images, PDF and the like) drawn inline on the page instead of in a separate window, a preview tab, and an expand action that gives the response the whole workspace. 代码 writes a request as cURL, Python, Go, Node.js or PHP; 文档 writes the request, a collection or the whole workspace as Markdown, shown as a rendered preview by default with a tab back to the source. A failed request gets a card that names the failing step, the address it dialled, and the reason, line by line. The divider between the two halves can be dragged, double-clicked back to its default, and its width is remembered with the session; below 760 points the workspace folds into a drawer and the response takes the frame.

Import / export sit in the same row. 导入 takes a Postman collection, keeping its groups and variables, and also takes back the workspace backup that 导出 produces: one JSON document marked `mypaste.hoppscotch.workspace` holding every collection, environment and history entry, copied to the clipboard (the oldest history goes first when it would exceed the host's one-line limit). Restoring merges by ID over the current workspace — existing items are left alone, missing ones are added, and importing the same backup twice adds nothing. The page opens blank and asks its own process for the saved workspace; any edit made before the answer arrives is merged with it rather than overwritten.

Every tree row has a context menu of its own kind — a request offers 打开 / 复制请求 / 重命名 / 删除, a folder 在这里新建请求 / 重命名文件夹 / 删除文件夹, a collection 新建请求 / 新建文件夹 / 重命名集合 / 删除集合 — and the toolbar's 复制 duplicates the open, saved request with its examples under a 副本 name, refusing an unsaved draft with a sentence instead. Clicking a collection's name opens that collection's document in the right half — every request under it, folders kept — while clicking a request brings the editor back and makes 文档 that one request's document.

The 脚本 page gives a request two JavaScript programs. The editor also lifts into a dialog-sized window — one click on it or on the expand button — with the same source and the same colouring on the left and a runtime reference on the right: where a script runs, which `pm.*` and `console.*` members exist, how to assert, the hard caps, and what is deliberately absent; Escape closes it, Tab indents, and every keystroke writes back to the inline editor. A pre-request script runs before the send and may change the method, URL, query parameters, headers and body or assign environment variables, and a post-response script that runs once the response is in, reading the status, headers and body, writing environment variables and asserting with `pm.test` / `pm.expect`. The editor is coloured by the page's one tokenizer (`pm.*`, `console.*`, strings, numbers, comments, keywords), and each edit is compiled once by the extension's own process, with the line and column shown under the editor on failure; a broken script still saves and is refused at send time. What the post script did comes back to the response's 脚本 page — every check passing or failing, its logs, the variables it changed — and that page opens itself when a check fails. Both programs run only inside a goja sandbox in the extension's separate process: no `fetch`, `XMLHttpRequest`, `require` or `process`, and no file or clipboard reach; each script is capped at 16 KiB and 3 seconds, may set at most 200 variables, and a script's edits still pass every URL and header check.

The compiled runtime is the only thing that dials a URL and the only thing that touches the saved document: one process per `hoppscotch.call`, one invocation line in and one answer line out. A WebSocket call is one whole session — connect, send, collect, close — with the transcript coming back in that single answer. A `Host` row in the headers asks one address for a named site, the same as curl's `--header "Host: …"`: the URL keeps the IP and the site name rides that row, so virtual hosts on one IP stay apart. The workspace lives in the extension's private storage, keyed by package ID, and goes away with the package. There is no account, no cloud sync, and no connection to any Hoppscotch service. `entity.read` is declared because the host requires it for text input piped from a menu page; the extension only reads and writes its own storage and never the host's history.

This repository is the extension's own source home, split out of the former `mypaste-code-extensions` monorepo. It contains only this extension's tracked source files. The published `.mypaste-plugin` archives and the marketplace index live in [`mypaste-extensions-catalog`](https://github.com/mypaste/mypaste-extensions-catalog).

The manifest speaks MyPaste plugin protocol v3. Installation, capability mediation, and content-digest verification are performed by the MyPaste desktop host.

## Files

- `mypaste.plugin.json`: package identity, capabilities (`entity.read`, `storage.plugin`), the menu page, and the internal `hoppscotch.call` command.
- `panel.html`: the settings menu page — the request builder, the 脚本 editor, the response pane with its script report, the collections and environment tree, and the workspace backup, calling `hoppscotch.call`.
- `src/`: the extension's own Go process.
  - `internal/api`: one HTTP exchange — URL building, timeout, redirects, the response body with images carried as base64 and its size caps — and the goja script sandbox that runs a request's pre-request and post-response programs.
  - `internal/ws`: one WebSocket session — connect, send, collect frames, close.
  - `internal/state`: validation of the saved workspace document before it is read or written.
  - `internal/hook`: the host line protocol, including `storage.plugin` reads and writes.
  - `cmd/mypaste-hoppscotch`: dispatch of `send` / `ws` / `check` / `load` / `save`.

## Build

```bash
cd src && CGO_ENABLED=0 go build -trimpath ./cmd/mypaste-hoppscotch
```

The released archive carries one binary per platform under `bin/<goos>/<goarch>/` (darwin arm64 and amd64) plus the manifest and the page.

## 致谢

工作区的信息组织与命名向 Hoppscotch 致敬（MIT）：https://github.com/hoppscotch/hoppscotch ，不含其代码或素材。脚本沙箱使用 goja（MIT）：https://github.com/dop251/goja 。导入 cURL 命令的语法与 curl 保持一致：https://curl.se 。

窗口、主题与剪贴板由 MyPaste 宿主提供：https://github.com/mypaste 。

## License

MIT. See [LICENSE](LICENSE).
