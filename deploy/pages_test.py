import tempfile
import unittest
from pathlib import Path

import pages


class PagesTest(unittest.TestCase):
    def test_artifact(self):
        with tempfile.TemporaryDirectory() as temp:
            site = Path(temp) / "site"
            pages.build(site)
            self.assertEqual({f.name for f in site.iterdir()}, {"index.html", "app.css", "app.js"})
            html = (site / "index.html").read_text()
            self.assertIn('href="app.css"', html)
            self.assertIn('src="app.js"', html)
            self.assertIn("connect-src 'self'", html)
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
