package procfs

import (
	"errors"
	"fmt"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

// CurrentBoot reads the boot the system is in now, and the login of the user within it.
func CurrentBoot() (Boot, error) {
	id, err := unix.Sysctl("kern.bootsessionuuid")
	if err != nil {
		return Boot{}, fmt.Errorf("boot id: %w", err)
	}
	if id == "" {
		return Boot{}, errors.New("boot id: empty")
	}
	started, err := unix.SysctlTimeval("kern.boottime")
	if err != nil {
		return Boot{}, fmt.Errorf("boot time: %w", err)
	}
	mine, err := unix.SysctlKinfoProcSlice("kern.proc.uid", os.Geteuid())
	if err != nil {
		return Boot{}, fmt.Errorf("login: %w", err)
	}
	var logins []Process
	for i := range mine {
		if unix.ByteSliceToString(mine[i].Proc.P_comm[:]) == "loginwindow" {
			logins = append(logins, statOf(&mine[i]).Process)
		}
	}
	return loginBoot(Boot{ID: id, StartedAt: time.Unix(started.Unix())}, logins), nil
}
