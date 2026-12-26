"""Exercise the catalog CLI with private SDK inputs and regular output files."""
import json
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest


ROOT = Path(__file__).resolve().parents[2]
SDK = Path("blood/sdk/entitytypes")


class Catalog(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory(dir=ROOT)
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        for source in (ROOT / SDK).glob("*/*.json"):
            target = self.root / source.relative_to(ROOT)
            target.parent.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(source, target)
        self.brightness = self.root / SDK / "brightnessv1"

    def cli(self, *args, error=None):
        result = subprocess.run([sys.executable, ROOT / "scripts/blood-catalog", *args],
                                cwd=self.root, text=True, capture_output=True)
        if error is None:
            self.assertEqual(result.returncode, 0, result.stderr)
        else:
            self.assertEqual(result.returncode, 1, result.stderr)
            self.assertIn(error, result.stderr)
        return result.stdout

    def test_regeneration_and_read_only_checks(self):
        self.cli(error="stale or missing")
        self.assertFalse((self.root / "contracts").exists())
        self.assertIn("25 types, 20 with 49 fields; 18 observed, 5 dispatched", self.cli("--write"))
        self.cli("--check")
        for name in ("state-fields", "operation-parameters"):
            path = Path("contracts", name, "v1", name + ".json")
            target = self.root / path
            expected = (ROOT / path).read_bytes()
            self.assertEqual(target.read_bytes(), expected)
            target.write_bytes(expected + b" ")
            self.cli(error=str(path))
            self.assertEqual(target.read_bytes(), expected + b" ")
            self.cli("--write")
            self.assertEqual(target.read_bytes(), expected)

    def test_invalid_definitions(self):
        state = self.brightness / "state.schema.json"
        manifest = self.brightness / "entitytype.json"
        parameters = self.brightness / "set-parameters.schema.json"
        for path, old, new, error in (
            (state, '"maximum": 100', '"maximum": 0', "invalid range"),
            (state, '"unit": "%"', '"unit": {"root":"support","path":"/missing"}', "unresolved"),
            (manifest, '"tolerance": 1', '"tolerance": -1', "invalid tolerance"),
            (manifest, '"observed"', '"dispatched"', "invalid satisfaction"),
            (parameters, '"type":', '"type":"object","type":', "duplicate key"),
            (parameters, '"type":', '"unknown":true,"type":', "unknown"),
        ):
            with self.subTest(error=error):
                original = path.read_text()
                self.assertIn(old, original)
                path.write_text(original.replace(old, new, 1))
                self.cli(error=error)
                path.write_text(original)


if __name__ == "__main__":
    unittest.main()
