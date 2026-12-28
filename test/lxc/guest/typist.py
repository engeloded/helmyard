"""Types into a program that runs in a terminal, as a person would. A job comes as JSON on the input:

  argv     the program
  steps    [PATTERN, TEXT] each: once the pattern is in what was said since the last text, and nothing
           more comes, the text is typed. "" types nothing and only waits.
  patience seconds for each step, and for the end

It prints JSON: "said" since each text that was typed, the first one before any; "status", null when the
program did not end; "stuck", the pattern that never came.
"""
import codecs
import fcntl
import json
import os
import pty
import re
import select
import signal
import struct
import sys
import termios
import time

ESCAPES = re.compile(r"\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07]*\x07|\x1b[=>()][A-Z0-9]?")
QUIET = 0.4


def main():
    job = json.load(sys.stdin)
    pid, terminal = pty.fork()
    if pid == 0:
        os.environ["TERM"] = "xterm-256color"
        os.execvp(job["argv"][0], job["argv"])
    fcntl.ioctl(terminal, termios.TIOCSWINSZ, struct.pack("HHHH", 50, 160, 0, 0))
    decoder, said, stuck, ended = codecs.getincrementaldecoder("utf-8")("replace"), [""], None, False
    steps, patience = list(job["steps"]), job.get("patience", 60)
    last = began = time.monotonic()
    while True:
        if select.select([terminal], [], [], 0.1)[0]:
            try:
                raw = os.read(terminal, 65536)
            except OSError:
                raw = b""
            if not raw:
                ended = True
                break
            said[-1] += decoder.decode(raw)
            last = time.monotonic()
            continue
        now = time.monotonic()
        if steps and now - last > QUIET and re.search(steps[0][0], ESCAPES.sub("", said[-1])):
            text = steps.pop(0)[1]
            if text:
                os.write(terminal, text.encode())
                said.append("")
            last = began = now
        elif now - began > patience:
            stuck = steps[0][0] if steps else "the end"
            break
    if not ended:
        os.kill(pid, signal.SIGHUP)
        time.sleep(1)
        try:
            os.kill(pid, signal.SIGKILL)
        except ProcessLookupError:
            pass
    status = os.waitstatus_to_exitcode(os.waitpid(pid, 0)[1])
    clean = [ESCAPES.sub("", one).replace("\r\n", "\n").replace("\r", "") for one in said]
    json.dump({"said": clean, "status": status if ended else None, "stuck": stuck}, sys.stdout)


main()
