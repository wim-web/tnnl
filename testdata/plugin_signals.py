#!/usr/bin/env python3
import fcntl
import os
from pathlib import Path
import pty
import select
import shutil
import signal
import subprocess
import sys
import termios
import tty


REDIRECTED = {"redirected", "background-redirected", "lose-foreground", "gain-foreground"}


def plugin():
    if sys.argv[1:] == ["--version"]:
        print("1.2.889.0")
        return 0

    mode = os.environ["TNNL_TEST_SIGNAL_MODE"]
    if mode == "background":
        return 0
    signal.alarm(12)
    if mode not in REDIRECTED:
        assert os.tcgetpgrp(0) == os.getpgrp()
        original = termios.tcgetattr(0)
        if mode in ("raw", "force"):
            tty.setraw(0)
        else:
            attrs = termios.tcgetattr(0)
            attrs[3] &= ~termios.ECHO
            termios.tcsetattr(0, termios.TCSANOW, attrs)

    def record(signum, _frame):
        os.write(1, signal.Signals(signum).name.encode() + b"\n")

    signal.signal(signal.SIGINT, record)
    signal.signal(signal.SIGTERM, record)
    print("ready", flush=True)
    if mode == "raw":
        assert os.read(0, 1) == b"\x03"
    else:
        assert os.read(0, 64) == b"finish\n"
    if mode not in REDIRECTED:
        termios.tcsetattr(0, termios.TCSANOW, original)
    print("cleaned", flush=True)
    return 23 if mode == "terminate" else 0


def set_foreground(slave, group):
    previous = signal.signal(signal.SIGTTOU, signal.SIG_IGN)
    try:
        os.tcsetpgrp(slave, group)
    finally:
        signal.signal(signal.SIGTTOU, previous)
    assert os.tcgetpgrp(slave) == group


def check_redirected(mode, child, terminal, slave, expect):
    if mode == "lose-foreground":
        assert os.tcgetpgrp(slave) == child.pid
        set_foreground(slave, os.getpgrp())
    if mode != "redirected":
        # The foreground job changes its settings while tnnl is in the background.
        assert os.tcgetpgrp(slave) == os.getpgrp()
        attrs = termios.tcgetattr(slave)
        attrs[6][termios.VMIN] = 7
        termios.tcsetattr(slave, termios.TCSANOW, attrs)
    expected = termios.tcgetattr(slave)
    if mode == "gain-foreground":
        set_foreground(slave, child.pid)

    parent_interrupt = mode in ("background-redirected", "lose-foreground")
    if parent_interrupt:
        child.send_signal(signal.SIGINT)
        expect(b"SIGTERM")
    else:
        assert os.tcgetpgrp(slave) == child.pid
        terminal.write(b"\x03")
        expect(b"SIGINT")
    child.stdin.write(b"finish\n")
    out, err = child.communicate(timeout=4)
    assert out == b"cleaned\n", out
    if parent_interrupt:
        assert child.returncode == 1 and b"context canceled" in err, (child.returncode, err)
        assert b"restore plugin terminal settings" not in err, err
    else:
        assert (child.returncode, err) == (0, b""), (child.returncode, err)
    restored = termios.tcgetattr(slave)
    assert restored == expected, (expected, restored)


def drive(binary, mode, directory):
    def timeout(_signum, _frame):
        raise TimeoutError("PTY session did not finish")

    signal.signal(signal.SIGALRM, timeout)
    signal.alarm(12)
    signal.signal(signal.SIGHUP, signal.SIG_IGN)
    fake = Path(directory) / "session-manager-plugin"
    shutil.copyfile(__file__, fake)
    fake.chmod(0o755)
    env = dict(
        os.environ,
        PATH=os.pathsep.join((directory, str(Path(sys.executable).parent), os.environ["PATH"])),
        TNNL_TEST_SIGNAL_COMMAND="1",
        TNNL_TEST_SIGNAL_MODE=mode,
    )
    master, slave = pty.openpty()
    os.setsid()
    fcntl.ioctl(slave, termios.TIOCSCTTY, 0)
    attrs = termios.tcgetattr(slave)
    attrs[6][termios.VMIN] = 3
    termios.tcsetattr(slave, termios.TCSANOW, attrs)
    original = termios.tcgetattr(slave)
    with os.fdopen(master, "wb", buffering=0) as terminal, os.fdopen(slave, "rb") as child_tty:
        def start_job():
            signal.signal(signal.SIGHUP, signal.SIG_DFL)
            os.setpgid(0, 0)
            if mode not in ("background", "background-redirected", "gain-foreground"):
                set_foreground(slave, os.getpgrp())
            os.close(slave)

        stdin = subprocess.PIPE if mode in REDIRECTED else child_tty
        child = subprocess.Popen(
            [binary, "-test.run=^TestInteractivePluginSignals$"],
            stdin=stdin, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
            bufsize=0, env=env, preexec_fn=start_job, pass_fds=(slave,),
        )
        try:
            if mode == "background":
                output = child.communicate(timeout=4)
                assert (child.returncode, output) == (0, (b"", b"")), (child.returncode, output)
                return

            def expect(event):
                readable, _, _ = select.select([child.stdout, child.stderr], [], [], 6)
                if child.stdout not in readable:
                    detail = child.stderr.read() if child.stderr in readable else b"timeout"
                    raise AssertionError(f"waiting for {event!r}: {detail!r}")
                line = child.stdout.readline().rstrip(b"\n")
                assert line == event, (line, event)

            expect(b"ready")
            if mode in REDIRECTED:
                check_redirected(mode, child, terminal, slave, expect)
                return
            if mode == "before-plugin":
                terminal.write(b"\x03")
                output = child.communicate(timeout=4)
                assert (child.returncode, output) == (1, (b"", b"context canceled\n")), (child.returncode, output)
                return
            assert not (termios.tcgetattr(slave)[3] & termios.ECHO)
            if mode in ("raw", "interrupt"):
                terminal.write(b"\x03")
                if mode != "raw":
                    expect(b"SIGINT")
                    terminal.write(b"finish\n")
            else:
                child.send_signal(signal.SIGTERM)
                expect(b"SIGTERM")
                if mode == "terminate":
                    terminal.write(b"finish\n")

            transcript, stderr = child.communicate(timeout=6)
            assert transcript.splitlines() == ([] if mode == "force" else [b"cleaned"]), transcript
            # The next keystroke also clears Darwin's PENDIN after leaving raw mode.
            terminal.write(b"x")
            assert select.select([master], [], [], 2)[0], "terminal echo is disabled"
            assert os.read(master, 1024) == b"x", "unexpected terminal echo"
            restored = termios.tcgetattr(slave)
            assert restored == original, (original, restored)
            if mode in ("raw", "interrupt"):
                assert (child.returncode, stderr) == (0, b""), (child.returncode, stderr)
            else:
                detail = b"exit status 23" if mode == "terminate" else b"signal: killed"
                assert child.returncode == 1 and detail in stderr, (child.returncode, stderr)
        finally:
            terminal.close()
            child_tty.close()
            if child.poll() is None:
                child.kill()
                child.wait(timeout=3)


if Path(sys.argv[0]).name == "session-manager-plugin":
    sys.exit(plugin())
drive(*sys.argv[1:])
