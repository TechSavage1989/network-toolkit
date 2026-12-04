"""Setup carries Microsoft's WebView2 online installer (windows.nsi,
WEBVIEW2_BOOTSTRAPPER; cmd/network-toolkit/webview_runtime_install.go)."""
from pathlib import Path
from unittest import mock
import re
import sys
import tempfile
import unittest

import github_release as release

ROOT = Path(__file__).resolve().parents[1]


class WebView2BootstrapperTest(unittest.TestCase):
    def test_only_a_windows_program_is_carried(self):
        with tempfile.TemporaryDirectory() as folder:
            good, page, empty = (Path(folder) / name for name in ('a.exe', 'b.exe', 'c.exe'))
            good.write_bytes(b'MZ' + bytes(100))
            page.write_bytes(b'<html>Executable files blocked</html>')
            empty.write_bytes(b'')
            self.assertEqual(release.check_webview2_bootstrapper(good), good.resolve())
            for path in (page, empty):
                with self.assertRaises(ValueError):
                    release.check_webview2_bootstrapper(path)

    def test_setup_build_passes_it_to_nsis(self):
        with tempfile.TemporaryDirectory() as folder:
            root = Path(folder)
            bootstrapper = root / 'MicrosoftEdgeWebview2Setup.exe'
            bootstrapper.write_bytes(b'MZ' + bytes(10))
            programs = {}
            for name in (release.EDITOR_EXE, release.TERMINAL_EXE, 'Network_Toolkit.exe'):
                (root / name).write_bytes(b'MZ')
                programs[name] = root / name
            exe = programs.pop('Network_Toolkit.exe')
            calls = []

            def fake_run(argv, **kwargs):
                calls.append(argv)
                setup = next(a for a in argv if 'DSETUP_EXE=' in a).split('=', 1)[1]
                Path(setup).write_bytes(b'MZ setup')
            with mock.patch.object(release.subprocess, 'run', side_effect=fake_run), \
                    mock.patch.object(release, 'check_windows_setup'), \
                    mock.patch.object(release, 'WEBVIEW2_BOOTSTRAPPER', bootstrapper):
                release.package_windows_setup(exe, '1.21.200', root, programs)
            self.assertTrue(any(a.endswith('DWEBVIEW2_BOOTSTRAPPER=' + str(bootstrapper.resolve())) for a in calls[0]), calls[0])
            calls.clear()
            with mock.patch.object(release.subprocess, 'run', side_effect=fake_run), \
                    mock.patch.object(release, 'check_windows_setup'), \
                    mock.patch.object(release, 'WEBVIEW2_BOOTSTRAPPER', None):
                release.package_windows_setup(exe, '1.21.200', root, programs)
            self.assertFalse(any('WEBVIEW2' in a for a in calls[0]))

    def test_a_signed_release_needs_it(self):
        argv = ['github_release.py', 'package', '--tag', 'v1.21.200', '--exe', 'x.exe', '--linux-x86-64', 'a', '--linux-aarch64', 'b', '--sign', 'sign code']
        with mock.patch.object(sys, 'argv', argv), mock.patch.object(release, 'package') as package:
            with self.assertRaises(BaseException):
                release.main()
            package.assert_not_called()

    def test_setup_runs_it_only_when_the_runtime_is_missing(self):
        script = (ROOT / 'scripts/installer/windows.nsi').read_text(encoding='utf-8')
        block = re.search(r'!ifdef WEBVIEW2_BOOTSTRAPPER\n(.*?)\n!endif', script, re.S)
        self.assertIsNotNone(block)
        body = block.group(1)
        self.assertIn('{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}', body)
        self.assertIn('ReadRegStr $0 HKLM', body)
        self.assertIn('ReadRegStr $1 HKCU', body)
        self.assertIn('/silent /install', body)
        # Never fatal: no Abort, no StopSetup, no error level.
        for word in ('Abort', 'StopSetup', 'SetErrorLevel', 'MessageBox'):
            self.assertNotIn(word, body)


if __name__ == '__main__':
    unittest.main()
