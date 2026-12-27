package procfs

import "fmt"

const maxWalked = 256

// Walk visits the processes below one, those nearer to it first and at most maxWalked. It goes no
// further down where visit says false, and passes over what ends meanwhile.
func Walk(root int, visit func(pid int) bool) error {
	level, seen := []int{root}, map[int]bool{root: true}
	for len(level) > 0 {
		pid := level[0]
		level = level[1:]
		children, err := ReadChildren(pid)
		if err != nil && !Exited(err) {
			return fmt.Errorf("processes below %d: %w", root, err)
		}
		for _, child := range children {
			if seen[child] {
				continue
			}
			if len(seen) > maxWalked {
				return nil
			}
			seen[child] = true
			if visit(child) {
				level = append(level, child)
			}
		}
	}
	return nil
}
