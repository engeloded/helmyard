package procfs

// Linux shows the environment of every process of the user, so no Kin is needed.
var (
	kinSnapshot func() ([]member, error)
	kinClassify func(pid int, key, value string) (marked, hidden bool)
)

func (k *Kin) watch() {}
