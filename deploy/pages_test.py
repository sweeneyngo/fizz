import tempfile
import unittest
from pathlib import Path

import pages
import publish
from unittest.mock import patch


class PagesTest(unittest.TestCase):
    @patch("publish.subprocess.check_output", side_effect=["abc", ""])
    @patch("publish.gh", side_effect=["abc", "sweeneyngo"])
    @patch("pages.check", side_effect=SystemExit("blocked"))
    def test_failed_probe_never_authorizes_release(self, check, gh, git):
        with self.assertRaisesRegex(SystemExit, "blocked"):
            publish.publish()
        self.assertEqual(gh.call_count, 2)

    @patch("publish.subprocess.check_output", side_effect=["abc", ""])
    @patch("publish.gh", side_effect=["abc", "sweeneyngo", "", RuntimeError, ""])
    @patch("pages.check")
    def test_dispatch_failure_clears_authorization(self, check, gh, git):
        with self.assertRaises(RuntimeError):
            publish.publish()
        check.assert_called_once()
        gh.assert_called_with("variable", "delete", publish.FLAG, "-R", publish.REPO)

    def test_artifact(self):
        with tempfile.TemporaryDirectory() as temp:
            site = Path(temp) / "site"
            pages.build(site)
            self.assertEqual({f.name for f in site.iterdir()}, {"index.html", "app.css", "app.js"})
            html = (site / "index.html").read_text()
            self.assertIn('href="app.css"', html)
            self.assertIn('src="app.js"', html)
            self.assertIn("connect-src 'self'", html)
            self.assertIn("font-src data:;", html)
            css = (site / "app.css").read_text()
            self.assertEqual(css.count("data:font/woff2;base64,"), 2)
            self.assertIn('fetch("api"', (site / "app.js").read_text())
            with self.assertRaises(FileExistsError):
                pages.build(site)

    def test_access_required_on_each_path(self):
        protected = (302, "https://test.cloudflareaccess.com/cdn-cgi/access/login/www.ifuxyl.dev")
        calls = []

        def guarded(host, path, method):
            calls.append((host, path, method))
            return protected

        pages.check(guarded)
        self.assertIn(("www.ifuxyl.dev", "/fizz/api", "POST"), calls)
        self.assertEqual(len(calls), 6)
        for target in calls:
            for bad in [(200, ""), (404, ""), (302, "https://other.invalid/"),
                        (302, "https://test.cloudflareaccess.com.other.invalid/cdn-cgi/access/login/")]:
                with self.assertRaises(SystemExit):
                    pages.check(lambda *args: bad if args == target else protected)


if __name__ == "__main__":
    unittest.main()
