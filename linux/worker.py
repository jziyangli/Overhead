"""One local worker at a time; deliver and commit one JSON line before reading the next."""
import json

from gi.repository import Gio, GLib
from state import config_home


class Worker:
    def __init__(self, binary, message, status):
        self.binary, self.message, self.status = str(binary), message, status
        self.process = None
        self.wanted = self.stopping = False
        self.retry = self.kill_timer = self.failures = 0

    def configure(self, enabled):
        self.wanted, self.failures = enabled, 0
        if self.retry:
            GLib.source_remove(self.retry)
            self.retry = 0
        if self.process and not self.stopping:
            self.stopping = True
            self.process.get_stdin_pipe().close(None)
            self.kill_timer = GLib.timeout_add_seconds(3, self._kill, self.process)
        elif not self.process and enabled:
            self._start()

    def _kill(self, proc):
        self.kill_timer = 0
        if self.process is proc:
            proc.force_exit()
        return False

    def _start(self):
        self.retry = 0
        flags = Gio.SubprocessFlags.STDIN_PIPE | Gio.SubprocessFlags.STDOUT_PIPE
        try:
            launcher = Gio.SubprocessLauncher.new(flags)
            launcher.setenv("XDG_CONFIG_HOME", str(config_home()), True)
            self.process = launcher.spawnv([self.binary])
        except GLib.Error:
            self._retry()
            return False
        self.stopping = False
        stream = Gio.DataInputStream.new(self.process.get_stdout_pipe())
        stream.read_line_async(GLib.PRIORITY_DEFAULT, None, self._line, self.process)
        return False

    def _line(self, stream, result, proc):
        try:
            line, size = stream.read_line_finish(result)
            if not size:
                proc.wait_async(None, self._exited)
                return
            if not self.stopping:
                msg = json.loads(bytes(line).decode("utf-8"))
                if not isinstance(msg, dict):
                    raise ValueError("Invalid monitoring message.")
                self.message(msg)
        except (GLib.Error, OSError, UnicodeError, ValueError, KeyError, TypeError) as err:
            self.status("Monitoring stopped. No unsaved encounter was acknowledged: " + str(err))
            self.configure(False)
        stream.read_line_async(GLib.PRIORITY_DEFAULT, None, self._line, proc)

    def _exited(self, proc, result):
        proc.wait_finish(result)
        self.process = None
        if self.kill_timer:
            GLib.source_remove(self.kill_timer)
            self.kill_timer = 0
        if self.wanted:
            if self.stopping:
                self._start()
            else:
                self._retry()

    def _retry(self):
        self.failures = min(6, self.failures + 1)
        delay = min(60, 2 ** self.failures)
        self.status(f"Monitoring worker stopped. Retrying in {delay} seconds.")
        self.retry = GLib.timeout_add_seconds(delay, self._start)

    def send(self, command):
        if not self.process or self.stopping:
            raise OSError("Monitoring worker is not running.")
        self.process.get_stdin_pipe().write_all((json.dumps(command) + "\n").encode("utf-8"), None)