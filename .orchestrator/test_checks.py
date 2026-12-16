"""Run with team test."""
import os
import subprocess
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from orchestrator import engine as team

class LMSChecks(unittest.TestCase):
    def test_selection(self):
        select = team.lab.select
        self.assertEqual(select(['README.md']), [])
        self.assertIn('browser.auth',select(['api/auth.go']))
        self.assertIn('api.integration',select(['postgres/schema.sql']))
        self.assertIn('db.schema',select(['postgres/migrations/006.sql']))
        self.assertIn('browser.workspace',select(['admin/src/App/index.js']))
        for name in ('checks.py','test_checks.py','project.toml','instructions.md'):
            self.assertEqual(select(['.orchestrator/'+name]),['team.test'])

    def test_missing_db_and_unknown_remain_pending(self):
        with tempfile.TemporaryDirectory() as tmp, patch.dict(os.environ,AUTH_TEST_DATABASE_URL='',LLMS_TEAM_DB=''), patch.object(team.lab,'copy_sources'):
            checks=['db.schema','api.integration','manual']
            pending, proof=team.lab.run(Path(tmp),checks)
            self.assertEqual(pending,checks)
            self.assertNotIn('failure',proof)

    def test_skipped_integration_is_not_pass(self):
        with tempfile.TemporaryDirectory() as tmp, patch.dict(os.environ,AUTH_TEST_DATABASE_URL='secret'), patch.object(team.lab,'copy_sources'), patch.object(team.sp,'run',return_value=subprocess.CompletedProcess([],0,'SKIP secret')):
            pending, proof=team.lab.run(Path(tmp),['api.integration'])
            self.assertEqual(pending,['api.integration'])
            self.assertNotIn('secret',(Path(tmp)/'gui.log').read_text())
