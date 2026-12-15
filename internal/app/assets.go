package app

import "github.com/thezzisu/bdwmtimegate/internal/codec"

// Classic PKU Gate entry splash adapted directly from live legacy BBS SSH welcome screen.
// Uses only pure ASCII and unambiguous fullwidth CJK so alignment is identical in UTF-8 and GB18030.
var classicWelcomeGateArt = []string{
	"                    \x1b[1;36m^_\x1b[36m*\x1b[m__\x1b[1;36m*\x1b[m__\x1b[1;35m*\x1b[m__\x1b[1;34m*\x1b[m__\x1b[1;33m*\x1b[m__\x1b[1;32m*\x1b[m__\x1b[1;31m*\x1b[m__\x1b[1;36m*\x1b[m__\x1b[1;35m*\x1b[m__\x1b[1;34m*\x1b[m__\x1b[1;33m*\x1b[m__\x1b[1;32m*\x1b[m__\x1b[1;31m*\x1b[m_^",
	"                   /   '  '   '   '   '`   `   `   `  `   \\",
	"                  /    /        \x1b[1;33m北  京  大  学\x1b[m        \\    \\",
	"               . '  /   /   /   \x1b[1;36mBBS.PKU.EDU.CN\x1b[m   \\   \\   \\  `  .",
	"            \x1b[1;33mU U U U U U U /U U U\\||/U UU U\\||/U U U\\ U U U U U U U\x1b[m",
	"               |\" \" \" \"\x1b[1;31m| |\x1b[m..---..\x1b[1;31m||\x1b[m/| \x1b[1;35m欢\x1b[m |\\\x1b[1;31m||\x1b[m..---..\x1b[1;31m| |\x1b[m\" \" \" \"|",
	" ==============| \" \" \" \x1b[1;31m| |\x1b[m..---..\x1b[1;31m||\x1b[m |    | \x1b[1;31m||\x1b[m..---..\x1b[1;31m| |\x1b[m \" \" \" |==============",
	"               |\" \" \" \"\x1b[1;31m| |\x1b[m..---..\x1b[1;31m||\x1b[m/| \x1b[1;35m迎\x1b[m |\\\x1b[1;31m||\x1b[m..---..\x1b[1;31m| |\x1b[m\" \" \" \"|",
	"               | \" \" \" \x1b[1;31m| |\x1b[m..---..\x1b[1;31m||\x1b[m |    | \x1b[1;31m||\x1b[m..---..\x1b[1;31m| |\x1b[m \" \" \" |",
	"     Y Y Y Y Y |\" \" \" \"\x1b[1;31m| |\x1b[m..---..\x1b[1;31m||\x1b[m/  \x1b[1;35m您\x1b[m  \\\x1b[1;31m||\x1b[m..---..\x1b[1;31m| |\x1b[m\" \" \" \"| Y Y Y Y Y",
	"                        /       /  \x1b[1;31m________\x1b[m  \\       \\",
	"                 /   /   /  /  / \x1b[1;32m____________\x1b[m \\  \\  \\   \\   \\",
	"                              /\x1b[1;33m________________\x1b[m\\",
}

// Classic PKU West Gate art for modern UTF-8 terminals where Unicode East Asian
// Ambiguous box/block glyphs (▄ ▁ ─ │ ╭ ╮ ▓ ◢ ◣ ☉) occupy 1 column instead of 2.
// Every line is mathematically centered at column 27.0.
var pkuGateArtUTF8 = []string{
	"            \x1b[1;33m▄▄▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▄▄\x1b[m",
	"          \x1b[1;31m◢\x1b[33m〓〓〓〓〓〓〓〓〓〓〓〓〓〓〓〓\x1b[31m◣\x1b[m",
	"     \x1b[1;33m@_\x1b[31m◢\x1b[33m〓〓〓〓〓〓〓〓〓〓〓〓〓〓〓〓〓〓〓\x1b[31m◣\x1b[33m_@\x1b[m",
	"      \x1b[1;32m\\__/\x1b[4m﹌\x1b[24m\\__/﹌\\__/\x1b[4m﹌﹌﹌﹌﹌\x1b[24m\\__/﹌\\__/\x1b[4m﹌\x1b[24m\\__/\x1b[m",
	"\x1b[33m______\x1b[m \x1b[1;31m||::::||────||\x1b[m \\\x1b[1;4;33;44m北京大學\x1b[m/ \x1b[1;31m||────||::::||\x1b[m \x1b[33m______\x1b[m",
	"       \x1b[1;31m||::::|||::|II╭──────────╮II|::|||::::||\x1b[m",
	" \x1b[1;36m博学\x1b[m  \x1b[1;31m||::::|||::||||::::││::::||||::|||::::||\x1b[m  \x1b[1;36m慎思\x1b[m",
	"       \x1b[1;31m||::::|||::||||:: \x1b[33m☉\x1b[31m││\x1b[33m☉\x1b[31m ::||||::|||::::||\x1b[m",
	" \x1b[1;36m审问\x1b[m  \x1b[1;33m▓▓▓▓▓▓\x1b[31m|||::||||::::││::::||||::|||\x1b[33m▓▓▓▓▓▓\x1b[m  \x1b[1;36m明辨\x1b[m",
	"\x1b[33m______\x1b[m\x1b[4m \x1b[1;33m▓▓▓▓▓▓\x1b[31m|||::||||::::││::::||||::|||\x1b[33m▓▓▓▓▓▓\x1b[m\x1b[4m \x1b[m\x1b[33m______\x1b[m",
	"                      \x1b[37m▄▄▄▄▄▄▄▄▄▄\x1b[m",
	"                   \x1b[37m▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄\x1b[m",
}

// Original PKU West Gate art from legacy bbshome/etc/menu.ini (S_MAIN) for
// GB18030 BBS terminals (FTerm/CTerm/FQTerm/Welly) where ambiguous glyphs are 2 columns wide.
var pkuGateArtGB = []string{
	"            \x1b[1;33m▄▁▁▁▁▁▁▁▁▁▁▁▁▁▄\x1b[m",
	"          \x1b[1;31m◢\x1b[33m〓〓〓〓〓〓〓〓〓〓〓〓〓〓〓\x1b[31m◣\x1b[m",
	"     \x1b[1;33m@_\x1b[31m◢\x1b[33m〓〓〓〓〓〓〓〓〓〓〓〓〓〓〓〓〓〓\x1b[31m◣\x1b[33m_@\x1b[m",
	"      \x1b[1;32m\\__/\x1b[4m﹌\x1b[24m\\__/﹌\\__/\x1b[4m﹌﹌﹌﹌﹌\x1b[24m\\__/﹌\\__/\x1b[4m﹌\x1b[24m\\__/\x1b[m",
	"\x1b[33m______\x1b[m \x1b[1;31m||::::||──||\x1b[m \\\x1b[1;4;33;44m北京大學\x1b[m/ \x1b[1;31m||──||::::||\x1b[m \x1b[33m______\x1b[m",
	"       \x1b[1;31m||::::|||∷|II╭────╮II|∷|||::::||\x1b[m",
	" \x1b[1;36m博学\x1b[m  \x1b[1;31m||::::|||∷||||∷∷│∷∷||||∷|||::::||\x1b[m  \x1b[1;36m慎思\x1b[m",
	"       \x1b[1;31m||::::|||∷||||∷\x1b[33m☉\x1b[31m│\x1b[33m☉\x1b[31m∷||||∷|||::::||\x1b[m",
	" \x1b[1;36m审问\x1b[m  \x1b[1;33m▓▓▓\x1b[31m|||∷||||∷∷│∷∷||||∷|||\x1b[33m▓▓▓\x1b[m  \x1b[1;36m明辨\x1b[m",
	"\x1b[33m______\x1b[m\x1b[4m \x1b[1;33m▓▓▓\x1b[31m|||∷||||∷∷│∷∷||||∷|||\x1b[33m▓▓▓\x1b[m\x1b[4m \x1b[m\x1b[33m______\x1b[m",
	"                      \x1b[37m▄▄▄▄▄\x1b[m",
	"                   \x1b[37m▄▄▄▄▄▄▄▄\x1b[m",
}

func pkuGateArtFor(encoding string) []string {
	if encoding == codec.EncodingGB18030 {
		return pkuGateArtGB
	}
	return pkuGateArtUTF8
}

const helpBoardList = `【讨论区列表快捷键】

  ↑ / k       上一项                ↓ / j       下一项
  PgUp / P    上一页                PgDn / N    下一页
  Home / End  首项 / 末项           Enter / →   进入讨论区 / 分区
  ← / q       返回上级              /           在当前列表搜索版面
  s           选择讨论区(支持空格补全) a / d      加入 / 移出收藏夹
  H           查看全站十大热点      h           显示本帮助
`

const helpArticleList = `【文章列表快捷键】

  ↑ / k       上一篇                ↓ / j       下一篇
  PgUp / P    上一页                PgDn / N    下一页
  Home / End  首页 / 末页           数字+回车   按页内编号跳转
  Enter / →   阅读文章              ← / q       返回版面列表
  t           切换 [主题模式] / [一般单帖模式]
  Ctrl-G      切换筛选 [全部] / [保留] / [附件]
  Ctrl-P      发表新文章            c           标记本版全部已读
  [ / ]       同主题上/下篇(单帖)   n           跳至本页首篇未读
  .           底栏显示完整标题      /           版内搜索
  x           浏览本版精华区        s           切换讨论区(空格补全)
  f           收藏 / 取消收藏本版   H           全站十大热点
  Ctrl-L      刷新列表
`

const helpReader = `【阅读文章快捷键】

  长文翻页层（底栏显示「下面还有喔」时）：
    Space / → / PgDn  下一页        PgUp        上一页
    ↓ / Enter / j     下一行        ↑ / k       上一行
    Home / End        文首 / 文尾   / / n       文内搜索 / 下一个
    :                 跳至指定行    q / ←       结束翻页

  篇尾操作层：
    Space / ↓ / →     下一篇 / 下一楼    ↑       上一篇 / 上一楼
    R / r             回复当前文章       p       只看本主题 / 切换单帖
    E                 编辑自己的文章     d       删除自己的文章
    Ctrl-C            转载到其他版面     + / -   赞 / 踩
    f                 展开长文全文       h / ?   显示本帮助
    q / ←             返回文章列表
`

const helpEditor = `【全屏编辑器快捷键】

  方向键              移动光标          Enter         换行
  Backspace / Delete  删除字符          Ctrl-O        切换 [插入]/[改写]
  Home / Ctrl-A       行首              End / Ctrl-E  行尾
  Ctrl-S / Ctrl-T     文首 / 文尾       PgUp / PgDn   上下翻页
  Ctrl-K              删除到行尾        Ctrl-Y        删除整行
  Ctrl-U              开始/取消区块选择 (反白高亮选中范围)
  Ctrl-C / Ctrl-D     复制 / 剪切选定区块 (非选择时 Ctrl-D 删当前字)
  Ctrl-V              粘贴剪贴板内容    Ctrl-L        重绘屏幕
  Esc s / Esc S       向后 / 向前查找   Esc n         继续查找下一个
  Esc g               跳至指定行号
  Esc f / Esc b       插入 ANSI 前景/背景色
  Esc r / Esc c       还原默认颜色 / 预览彩色效果
  Esc e / Esc i       存至 / 读入暂存盘 (0-7)
  Ctrl-W / Ctrl-X     完成并确认发表    Ctrl-Q        显示本帮助
`
