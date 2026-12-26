//go:build !nogui

package gui

import (
	"errors"
	"fmt"
	"strings"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/update"
)

// The Windows app opened from Downloads installs itself (update.Settle),
// and the first time it asks where, in a dialog of Windows' own
// (installdir_windows.go): the folder, Install, Change… and Cancel, as an
// installer's folder page has them (feng_21795_78266 on Discord).

// installWords are the dialog's words in one language: its title, the
// question, the two buttons, the folder picker's title, and what is said
// when the folder can't be used: one only an administrator can write
// to, one downloads land in, one that is another account's of this
// computer, and any other failure; and, under it all,
// that the download it was started from can be deleted once installed
// (keep): the install copies it and leaves it where it is
// (@jiangshangmuyun on X found "the original is still there").
type installWords struct {
	title, ask, install, change, pick string
	admin, downloads, others, failed  string
	keep                              string
}

var installText = map[string]installWords{
	"en": {
		title: "magpie", ask: "Install magpie in this folder?", install: "Install", change: "Change…",
		pick:      "Choose where to install magpie",
		admin:     "Only an administrator can write to %s. magpie is installed for you alone and updates itself, so choose a folder of your own.",
		downloads: "Downloads land in %s. Choose another folder.",
		others:    "Another account on this computer can change what is in %s. Choose another folder.",
		failed:    "magpie can't be installed in %s: %v",
		keep:      "Once magpie is installed, you can delete %s.",
	},
	"zh": {
		title: "magpie", ask: "把 magpie 安装到这个文件夹？", install: "安装", change: "更改…",
		pick:      "选择 magpie 的安装位置",
		admin:     "只有管理员才能写入 %s。magpie 只为你安装，并会自己更新，请选择一个你自己的文件夹。",
		downloads: "%s 是下载存放的地方，请选择另一个文件夹。",
		others:    "这台电脑上的另一个账户可以更改 %s 里的内容，请选择另一个文件夹。",
		failed:    "magpie 无法安装到 %s：%v",
		keep:      "安装完成后，可以删除 %s。",
	},
	"zh-TW": {
		title: "magpie", ask: "把 magpie 安裝到這個資料夾？", install: "安裝", change: "變更…",
		pick:      "選擇 magpie 的安裝位置",
		admin:     "只有系統管理員才能寫入 %s。magpie 只為你安裝，並會自己更新，請選擇一個你自己的資料夾。",
		downloads: "%s 是下載存放的地方，請選擇另一個資料夾。",
		others:    "這部電腦上的另一個帳戶可以更改 %s 裡的內容，請選擇另一個資料夾。",
		failed:    "magpie 無法安裝到 %s：%v",
		keep:      "安裝完成後，可以刪除 %s。",
	},
	"ja": {
		title: "magpie", ask: "このフォルダーに magpie をインストールしますか？", install: "インストール", change: "変更…",
		pick:      "magpie のインストール先を選択",
		admin:     "%s に書き込めるのは管理者だけです。magpie はあなた専用にインストールされ、自分で更新するので、あなた自身のフォルダーを選んでください。",
		downloads: "%s はダウンロードの保存先です。別のフォルダーを選んでください。",
		others:    "このコンピューターの別のアカウントが %s の中身を変更できます。別のフォルダーを選んでください。",
		failed:    "%s に magpie をインストールできません：%v",
		keep:      "インストール後は %s を削除してかまいません。",
	},
	"de": {
		title: "magpie", ask: "magpie in diesem Ordner installieren?", install: "Installieren", change: "Ändern…",
		pick:      "Speicherort für magpie wählen",
		admin:     "Nur ein Administrator darf in %s schreiben. magpie wird nur für Sie installiert und aktualisiert sich selbst, wählen Sie also einen eigenen Ordner.",
		downloads: "In %s landen Downloads. Wählen Sie einen anderen Ordner.",
		others:    "Ein anderes Konto auf diesem Computer kann den Inhalt von %s ändern. Wählen Sie einen anderen Ordner.",
		failed:    "magpie kann nicht in %s installiert werden: %v",
		keep:      "Nach der Installation können Sie %s löschen.",
	},
	"ko": {
		title: "magpie", ask: "이 폴더에 magpie를 설치할까요?", install: "설치", change: "변경…",
		pick:      "magpie 설치 위치 선택",
		admin:     "%s 폴더에는 관리자만 파일을 쓸 수 있어요. magpie는 이 사용자 계정에만 설치되고 스스로 업데이트하니 내 폴더를 선택해 주세요.",
		downloads: "%s 폴더는 다운로드가 저장되는 곳이에요. 다른 폴더를 선택해 주세요.",
		others:    "이 컴퓨터의 다른 계정이 %s 폴더의 내용을 바꿀 수 있어요. 다른 폴더를 선택해 주세요.",
		failed:    "%s 폴더에 magpie를 설치할 수 없어요: %v",
		keep:      "magpie를 설치한 뒤에는 %s 파일을 삭제해도 돼요.",
	},
}

// installWordsFor is the dialog's words in lang (trayLang's), English
// where it has none.
func installWordsFor(lang string) installWords {
	if w, ok := installText[lang]; ok {
		return w
	}
	return installText["en"]
}

// footer says that exe, the download the dialog was opened from, can be
// deleted once magpie is installed; "" when exe isn't known.
func (w installWords) footer(exe string) string {
	if exe == "" {
		return ""
	}
	return fmt.Sprintf(w.keep, exe)
}

// refusal is what the dialog says about dir, which check refused with err.
func (w installWords) refusal(dir string, err error) string {
	switch {
	case errors.Is(err, update.ErrNeedsAdmin):
		return fmt.Sprintf(w.admin, dir)
	case errors.Is(err, update.ErrDownloadFolder):
		return fmt.Sprintf(w.downloads, dir)
	case errors.Is(err, appdir.ErrOthersFolder):
		return fmt.Sprintf(w.others, dir)
	}
	return fmt.Sprintf(w.failed, dir, err)
}

// unanswerable says why the install question would go unanswered, ""
// when someone can answer it: ci is the CI variable every CI service
// sets (GitHub's, GitLab's, Azure's: true or 1), visible whether the
// desktop is one a person sees (installdir_windows.go).
func unanswerable(ci string, visible bool) string {
	switch strings.ToLower(strings.TrimSpace(ci)) {
	case "", "0", "false", "no":
	default:
		return "CI=" + ci
	}
	if !visible {
		return "no one sees this desktop"
	}
	return ""
}
