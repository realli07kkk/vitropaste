//go:build !cgo

package windows

import (
	"bytes"
	"encoding/xml"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

const taskName = "VitroPasteAdmin"

func task(args ...string) ([]byte, error) {
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(filepath.Join(system, "schtasks.exe"), args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Output()
}
func taskXMLMatches(raw []byte, exe string) bool {
	if len(raw) >= 2 && (raw[0] == 0xff && raw[1] == 0xfe || raw[1] == 0) {
		if raw[0] == 0xff {
			raw = raw[2:]
		}
		var u []uint16
		for len(raw) >= 2 {
			u = append(u, uint16(raw[0])|uint16(raw[1])<<8)
			raw = raw[2:]
		}
		raw = []byte(string(utf16.Decode(u)))
	}
	if i := bytes.Index(raw, []byte("?>")); i >= 0 {
		raw = raw[i+2:]
	}
	var spec struct {
		Exec     []struct{ Command, Arguments string } `xml:"Actions>Exec"`
		RunLevel string                                `xml:"Principals>Principal>RunLevel"`
	}
	return xml.Unmarshal(raw, &spec) == nil && len(spec.Exec) == 1 && strings.EqualFold(strings.Trim(spec.Exec[0].Command, "\""), exe) && spec.Exec[0].Arguments == restarted && spec.RunLevel == "HighestAvailable"
}
func AdminTaskReady() bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	raw, err := task("/Query", "/TN", taskName, "/XML")
	return err == nil && taskXMLMatches(raw, exe)
}
func SyncAdminTask(enabled bool) error {
	if !Elevated() {
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	raw, queryErr := task("/Query", "/TN", taskName, "/XML")
	if !enabled {
		if queryErr != nil {
			return nil
		}
		_, err = task("/Delete", "/TN", taskName, "/F")
		return err
	}
	if queryErr == nil && taskXMLMatches(raw, exe) {
		return nil
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	var cmd bytes.Buffer
	xml.EscapeText(&cmd, []byte(exe))
	spec := `<?xml version="1.0" encoding="UTF-16"?><Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task"><Triggers/><Principals><Principal id="Owner"><UserId>` + user.User.Sid.String() + `</UserId><LogonType>InteractiveToken</LogonType><RunLevel>HighestAvailable</RunLevel></Principal></Principals><Settings><MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy><DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries><StopIfGoingOnBatteries>false</StopIfGoingOnBatteries><ExecutionTimeLimit>PT0S</ExecutionTimeLimit></Settings><Actions Context="Owner"><Exec><Command>` + cmd.String() + `</Command><Arguments>` + restarted + `</Arguments></Exec></Actions></Task>`
	f, err := os.CreateTemp("", "vitropaste-task-*.xml")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	v := wide("\ufeff" + spec)
	_, err = f.Write(v[:len(v)-2])
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	_, err = task("/Create", "/TN", taskName, "/XML", f.Name(), "/F")
	return err
}
