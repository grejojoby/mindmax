#!/usr/bin/env python3
"""Explicit Docker integration regression; excluded from the fast unit-test command."""
import unittest
from benchmark import Database, invalid_results_query


class PostgresPermissionTests(unittest.TestCase):
    def test_result_validator_catches_null_share_and_permission_changes(self):
        with Database() as db:
            db.sql('''CREATE TABLE documents(id integer PRIMARY KEY,owner_balanced integer,
                deleted boolean,share_user integer,share_until timestamptz,revoked boolean);
                CREATE TABLE chunks_f32(id integer,document_id integer,is_current boolean);
                INSERT INTO documents VALUES
                (1,2,false,NULL,NULL,false),(2,1,false,NULL,NULL,false),
                (3,2,false,1,'2027-01-01',false),(4,2,false,1,'2026-11-10',false),
                (5,2,false,1,'2027-01-01',true),(6,1,true,NULL,NULL,false),
                (7,1,false,NULL,NULL,false);
                INSERT INTO chunks_f32 SELECT id,id,id<>7 FROM documents;''')
            for chunk in (1,4,5,6,7):
                with self.subTest(chunk=chunk):
                    self.assertEqual(int(db.sql(invalid_results_query('f32','balanced',1,[chunk]))),1)
            for chunk in (2,3):
                with self.subTest(chunk=chunk):
                    self.assertEqual(int(db.sql(invalid_results_query('f32','balanced',1,[chunk]))),0)


if __name__=='__main__':
    unittest.main()
