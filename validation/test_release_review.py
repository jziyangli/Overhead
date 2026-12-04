from pathlib import Path
import subprocess
import tempfile
import unittest

from release_review import review


class ReleaseReviewTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.repo = Path(temp.name)
        self.git("init", "-b", "main")
        self.git("config", "user.name", "Maintainer")
        self.git("config", "user.email", "maintainer@example.invalid")
        self.commit("Original", "baseline")
        self.git("tag", "v2.2.9")

    def git(self, *args):
        subprocess.run(["git", "-c", "commit.gpgsign=false", "-c", "tag.gpgSign=false",
                        *args], cwd=self.repo, check=True, capture_output=True)

    def commit(self, message, name):
        (self.repo / name).write_text(message, encoding="utf-8")
        self.git("add", name)
        self.git("commit", "-m", message)

    def test_mixed_authors_merge_and_unpublished_tag(self):
        self.commit("Already shipped", "older")
        self.git("tag", "-a", "v2.2.10", "-m", "Published")
        self.git("switch", "-c", "topic")
        self.git("config", "user.name", "Contributor")
        self.commit("Improved history → details", "history")
        self.git("switch", "main")
        self.git("config", "user.name", "Maintainer")
        self.commit("Manual change", "settings")
        self.git("tag", "v2.3.0")
        self.git("merge", "--no-ff", "topic", "-m", "Merge topic")
        result = review(self.repo, ["v2.2.10", "v2.2.9"])
        self.assertNotIn("Already shipped", result)
        for title in ("Manual change", "Improved history → details", "Merge topic"):
            self.assertEqual(result.count(title), 1)

    def test_first_release_squash_and_unmerged_work(self):
        self.git("switch", "-c", "topic")
        self.commit("Unmerged title", "feature")
        self.git("switch", "main")
        self.assertNotIn("Unmerged title", review(self.repo, []))
        self.git("merge", "--squash", "topic")
        self.git("commit", "-m", "Added feature (#12)")
        result = review(self.repo, [])
        self.assertIn("Original", result)
        self.assertIn("Added feature (#12)", result)
        self.assertNotIn("Unmerged title", result)

    def test_reverted_work_stays_in_history_but_not_net_changes(self):
        self.commit("Add temporary file", "temporary")
        self.git("revert", "--no-edit", "HEAD")
        result = review(self.repo, ["v2.2.9"])
        self.assertIn("Add temporary file", result)
        self.assertNotIn("temporary", result.split("Net file changes")[1])

    def test_divergent_release_is_not_silently_ignored(self):
        self.git("switch", "-c", "side")
        self.commit("Separate fix", "fix")
        self.git("tag", "v2.2.10")
        self.git("switch", "main")
        with self.assertRaises(ValueError):
            review(self.repo, ["v2.2.10"])


if __name__ == "__main__":
    unittest.main()
