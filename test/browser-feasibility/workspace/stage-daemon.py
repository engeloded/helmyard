"""Use portable teardown in the private copy of the pinned E2E daemon helper."""
from pathlib import Path
import sys

helper = Path(sys.argv[1])
source = helper.read_text()
start = source.index('interface Running')
end = source.index('const sleep', start)
source = source[:start] + 'const owned = new Map<string, cp.ChildProcess>()\n\n' + source[end:]
anchor = '  child.unref()'
assert source.count(anchor) == 1
source = source.replace(anchor, '  owned.set(state.root, child)\n' + anchor)
start = source.index('/** Stops the daemon')
helper.write_text(source[:start] + '''/** Reap only the child launched by this run, including on Darwin. */
export async function stopDaemon(state: E2EState): Promise<void> {
  const child = owned.get(state.root)
  if (!child) return
  owned.delete(state.root)
  if (child.exitCode !== null || child.signalCode !== null || !child.pid) return

  const exited = new Promise<void>((resolve) => child.once('exit', () => resolve()))
  child.kill('SIGTERM')
  for (let attempt = 0; attempt < 100; attempt += 1) {
    if (child.exitCode !== null || child.signalCode !== null) return
    await sleep(100)
  }
  child.kill('SIGKILL')
  await exited
}
''')
