package tuidrive

// wholeConPTY is the first Windows build whose own ConPTY (kernel32's,
// which runs System32\conhost.exe) takes a long paste whole. Below it
// the system's conhost loses one of two ways:
//   - Windows 10 (conhost 10.0.19041) drops a paste's bracketed-paste
//     marks and 1024-byte blocks of a long write (#5205);
//   - Windows 11 21H2, 22H2 and 23H2 (22000, 22621, 22631) read input
//     256 bytes at a time and parse each read alone, so a sequence a read
//     ends inside comes out as text: agy-tui's reporter on 22000.2538 got
//     "W_zard" and "Loc_l" in a pasted path (magpie-community/plugins#2072,
//     its system conhost, no conpty folder). They also
//     cap a sequence's numbers at 32767, so every character from U+8000
//     on (most CJK, emoji) sent as a key record arrives as U+7FFF
//     (plugins#2080).
//
// Microsoft fixed the cap in microsoft/terminal#13667 (Windows Terminal
// 1.14/1.15, August 2022) and the split reads in #16466 and #16470 (1.19
// and 1.20, January 2024). Windows 11 24H2 (26100), built in 2024, is
// the first to carry both. Run on the same paste sets, the conhosts of
// 22000.2538 and 22621.675 lose them, and those of 26100.1 to 26100.9818
// take them whole.
const wholeConPTY = 26100

// systemConPTYCuts is whether Windows' own ConPTY on build loses a long
// paste or its characters from U+8000 on: where a ConPTY of magpie's (a
// release's, internal/conptypair) is used instead, and where a message cut
// on the way in is told a conpty folder fixes it.
func systemConPTYCuts(build uint32) bool { return build < wholeConPTY }
