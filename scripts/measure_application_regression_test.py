import runpy
from pathlib import Path
import unittest

measure = runpy.run_path(Path(__file__).with_name("measure-application-regression.py"))
read_cases = measure["read_cases"]
GROUPS = measure["GROUPS"]


class MeasureApplicationTest(unittest.TestCase):
    def setUp(self):
        self.parent, children = GROUPS["crash"]
        self.names = [self.parent, *(self.parent + "/" + name for name in children)]
        self.log = "\n".join(f"    --- PASS: {name} (1.00s)" for name in self.names)

    def test_accepts_exact_parent_and_every_original_child(self):
        self.assertEqual(set(read_cases(self.log, "crash")), set(self.names))

    def test_rejects_skipped_missing_duplicate_and_unexpected_cases(self):
        for bad in (
            self.log.replace("PASS", "SKIP", 1),
            self.log.rsplit("\n", 1)[0],
            self.log + "\n" + self.log.splitlines()[-1],
            self.log + "\n--- PASS: TestUnexpected (0.01s)",
        ):
            with self.subTest(log=bad), self.assertRaises(ValueError):
                read_cases(bad, "crash")
