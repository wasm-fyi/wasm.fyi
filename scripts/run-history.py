#!/usr/bin/env python3
"""
6-month weekly historical release capture runner (2026-06-07 .. 2026-12-06).

For each tagged runtime, builds each unique weekly release tag once, runs one
lock-coordinated 163-workload capture stamping every weekly Sunday where that
tag was the latest release, and deletes the temporary SDK build tree immediately.
"""
import argparse
import datetime
import json
import os
import platform
import re
import shutil
import subprocess
import sys
import tempfile
import time
import urllib.request

WEEKS = [(datetime.date(2026, 6, 7) + datetime.timedelta(days=7 * i)).isoformat() for i in range(27)]

# Curated 6-month weekly tag schedules (tag -> list of weekly Sundays where it was latest).
# Built from upstream crates.io / GitHub release dates for 2026-06-07 .. 2026-12-06.
HISTORY_PLAN = {
    "wago": [
        ("v0.1.0-beta.8",  ["2026-06-07", "2026-06-14", "2026-06-21"]),
        ("v0.1.0-beta.9",  ["2026-06-28", "2026-07-05", "2026-07-12"]),
        ("v0.1.0-beta.10", ["2026-07-19", "2026-07-26", "2026-08-02"]),
        ("v0.1.0-beta.11", ["2026-08-09", "2026-08-16", "2026-08-23", "2026-08-30"]),
        ("v0.1.0-beta.12", ["2026-09-06", "2026-09-13", "2026-09-20"]),
        ("v0.1.0-beta.13", ["2026-09-27", "2026-10-04", "2026-10-11", "2026-10-18"]),
        ("v0.1.0-beta.14", ["2026-10-25", "2026-11-01", "2026-11-08", "2026-11-15"]),
        ("v0.1.0-beta.15", ["2026-11-22", "2026-11-29", "2026-12-06"]),
    ],
    "wazero": [
        ("v1.10.1", ["2025-12-07", "2025-12-14"]),
        ("v1.11.0", ["2025-12-21", "2025-12-28", "2026-01-04", "2026-01-11", "2026-01-18", "2026-01-25", "2026-02-01", "2026-02-08", "2026-02-15", "2026-02-22", "2026-03-01", "2026-03-08", "2026-03-15", "2026-03-22", "2026-03-29", "2026-04-05", "2026-04-12", "2026-04-19", "2026-04-26", "2026-05-03", "2026-05-10", "2026-05-17", "2026-05-24", "2026-06-07", "2026-06-14", "2026-06-21", "2026-06-28", "2026-07-05", "2026-07-12", "2026-07-19", "2026-07-26", "2026-08-02", "2026-08-09", "2026-08-16", "2026-08-23", "2026-08-30", "2026-09-06", "2026-09-13", "2026-09-20"]),
        ("v1.12.0", ["2026-05-31", "2026-09-27", "2026-10-04", "2026-10-11", "2026-10-18", "2026-10-25", "2026-11-01", "2026-11-08", "2026-11-15", "2026-11-22", "2026-11-29", "2026-12-06"]),
    ],
    "wazy": [
        ("v0.5.0", ["2026-06-07", "2026-06-14", "2026-06-21", "2026-06-28", "2026-07-05", "2026-07-12", "2026-07-19", "2026-07-26"]),
        ("v0.7.0", ["2026-08-02", "2026-08-09", "2026-08-16", "2026-08-23", "2026-08-30", "2026-09-06", "2026-09-13"]),
        ("v0.8.0", ["2026-09-20", "2026-09-27", "2026-10-04", "2026-10-11", "2026-10-18"]),
        ("v0.8.1", ["2026-10-25", "2026-11-01", "2026-11-08", "2026-11-15"]),
        ("v0.8.2", ["2026-11-22", "2026-11-29", "2026-12-06"]),
    ],
    "wasmtime": [
        ("39.0.1", ["2025-12-07", "2025-12-14", "2025-12-21"]),
        ("40.0.0", ["2025-12-28", "2026-01-04"]),
        ("40.0.1", ["2026-01-11"]),
        ("40.0.2", ["2026-01-18"]),
        ("41.0.0", ["2026-01-25"]),
        ("41.0.1", ["2026-02-01"]),
        ("41.0.3", ["2026-02-08", "2026-02-15", "2026-02-22"]),
        ("42.0.1", ["2026-03-01", "2026-03-08", "2026-03-15"]),
        ("43.0.0", ["2026-03-22", "2026-03-29", "2026-04-05"]),
        ("43.0.1", ["2026-04-12", "2026-04-19"]),
        ("44.0.0", ["2026-04-26"]),
        ("44.0.1", ["2026-05-03", "2026-05-10", "2026-05-17"]),
        ("45.0.0", ["2026-05-24", "2026-05-31"]),
        ("45.0.2", ["2026-06-07", "2026-06-14", "2026-06-21", "2026-06-28"]),
        ("46.0.1", ["2026-07-05", "2026-07-12", "2026-07-19", "2026-07-26"]),
        ("47.0.3", ["2026-08-02", "2026-08-09", "2026-08-16", "2026-08-23"]),
        ("48.0.2", ["2026-08-30", "2026-09-06", "2026-09-13", "2026-09-20"]),
        ("49.0.3", ["2026-09-27", "2026-10-04", "2026-10-11", "2026-10-18"]),
        ("50.0.1", ["2026-10-25", "2026-11-01", "2026-11-08", "2026-11-15"]),
        ("51.0.1", ["2026-11-22", "2026-11-29", "2026-12-06"]),
    ],
    "wasmer": [
        ("6.1.0", ["2025-12-07", "2025-12-14", "2025-12-21", "2025-12-28", "2026-01-04", "2026-01-11", "2026-01-18", "2026-01-25"]),
        ("7.0.0", ["2026-02-01"]),
        ("7.0.1", ["2026-02-08", "2026-02-15", "2026-02-22", "2026-03-01", "2026-03-08", "2026-03-15", "2026-03-22"]),
        ("7.1.0", ["2026-03-29", "2026-04-05", "2026-04-12", "2026-04-19", "2026-04-26", "2026-05-03", "2026-05-10", "2026-05-17", "2026-05-24", "2026-05-31", "2026-06-07", "2026-06-14", "2026-06-21", "2026-06-28"]),
        ("7.2.1", ["2026-07-05", "2026-07-12", "2026-07-19", "2026-07-26"]),
        ("7.3.0", ["2026-08-02", "2026-08-09", "2026-08-16", "2026-08-23", "2026-08-30"]),
        ("7.4.2", ["2026-09-06", "2026-09-13", "2026-09-20", "2026-09-27", "2026-10-04", "2026-10-11"]),
        ("7.5.0", ["2026-10-18", "2026-10-25", "2026-11-01", "2026-11-08", "2026-11-15", "2026-11-22", "2026-11-29", "2026-12-06"]),
    ],
    "wasmi": [
        ("1.0.3", ["2025-12-07"]),
        ("1.0.4", ["2025-12-14"]),
        ("1.0.5", ["2025-12-21"]),
        ("1.0.6", ["2025-12-28", "2026-01-04"]),
        ("1.0.7", ["2026-01-11", "2026-01-18", "2026-01-25"]),
        ("1.0.8", ["2026-02-01", "2026-02-08"]),
        ("1.0.9", ["2026-02-15", "2026-02-22", "2026-03-01", "2026-03-08", "2026-03-15", "2026-03-22", "2026-03-29", "2026-04-05", "2026-04-12", "2026-04-19", "2026-04-26", "2026-05-03", "2026-05-10", "2026-05-17", "2026-05-24", "2026-05-31", "2026-06-07", "2026-06-14", "2026-06-21", "2026-06-28", "2026-07-05", "2026-07-12", "2026-07-19"]),
        ("1.1.0", ["2026-07-26", "2026-08-02", "2026-08-09", "2026-08-16", "2026-08-23", "2026-08-30", "2026-09-06"]),
        ("2.0.4", ["2026-09-13", "2026-09-20", "2026-09-27", "2026-10-04", "2026-10-11", "2026-10-18", "2026-10-25"]),
        ("2.0.5", ["2026-11-01", "2026-11-08", "2026-11-15", "2026-11-22", "2026-11-29", "2026-12-06"]),
    ],
    "submilli": [
        ("0.1.4",  ["2026-06-07", "2026-06-14", "2026-06-21", "2026-06-28", "2026-07-05", "2026-07-12"]),
        ("0.1.9",  ["2026-07-19", "2026-07-26", "2026-08-02", "2026-08-09", "2026-08-16", "2026-08-23"]),
        ("0.1.12", ["2026-08-30", "2026-09-06", "2026-09-13", "2026-09-20", "2026-09-27", "2026-10-04", "2026-10-11", "2026-10-18"]),
        ("0.2.0",  ["2026-10-25", "2026-11-01", "2026-11-08", "2026-11-15", "2026-11-22", "2026-11-29", "2026-12-06"]),
    ],
    "wamr": [
        ("2.4.4", ["2025-12-07", "2025-12-14", "2025-12-21", "2025-12-28", "2026-01-04", "2026-01-11", "2026-01-18", "2026-01-25", "2026-02-01", "2026-02-08", "2026-02-15", "2026-02-22", "2026-03-01", "2026-03-08", "2026-03-15", "2026-03-22", "2026-03-29", "2026-04-05", "2026-04-12", "2026-04-19", "2026-04-26", "2026-05-03", "2026-05-10", "2026-05-17", "2026-05-24", "2026-05-31", "2026-06-07", "2026-06-14", "2026-06-21", "2026-06-28", "2026-07-05", "2026-07-12", "2026-07-19", "2026-07-26", "2026-08-02"]),
        ("2.4.5", ["2026-08-09", "2026-08-16", "2026-08-23", "2026-08-30", "2026-09-06", "2026-09-13", "2026-09-20", "2026-09-27", "2026-10-04"]),
        ("2.4.6", ["2026-10-11", "2026-10-18", "2026-10-25", "2026-11-01", "2026-11-08", "2026-11-15", "2026-11-22", "2026-11-29", "2026-12-06"]),
    ],
    "wasm3": [
        ("0.5.0", ["2025-12-07", "2025-12-14", "2025-12-21", "2025-12-28", "2026-01-04", "2026-01-11", "2026-01-18", "2026-01-25", "2026-02-01", "2026-02-08", "2026-02-15", "2026-02-22", "2026-03-01", "2026-03-08", "2026-03-15", "2026-03-22", "2026-03-29", "2026-04-05", "2026-04-12", "2026-04-19", "2026-04-26", "2026-05-03", "2026-05-10", "2026-05-17", "2026-05-24", "2026-05-31", "2026-06-07", "2026-06-14", "2026-06-21", "2026-06-28", "2026-07-05", "2026-07-12", "2026-07-19", "2026-07-26", "2026-08-02", "2026-08-09", "2026-08-16", "2026-08-23", "2026-08-30", "2026-09-06"]),
        ("0.9.0", ["2026-09-13", "2026-09-20", "2026-09-27", "2026-10-04", "2026-10-11", "2026-10-18", "2026-10-25", "2026-11-01", "2026-11-08", "2026-11-15", "2026-11-22", "2026-11-29", "2026-12-06"]),
    ],
    "wasmtime-winch": [
        ("39.0.1", ["2025-12-07", "2025-12-14", "2025-12-21"]),
        ("40.0.0", ["2025-12-28", "2026-01-04"]),
        ("40.0.1", ["2026-01-11"]),
        ("40.0.2", ["2026-01-18"]),
        ("41.0.0", ["2026-01-25"]),
        ("41.0.1", ["2026-02-01"]),
        ("41.0.3", ["2026-02-08", "2026-02-15", "2026-02-22"]),
        ("42.0.1", ["2026-03-01", "2026-03-08", "2026-03-15"]),
        ("43.0.0", ["2026-03-22", "2026-03-29", "2026-04-05"]),
        ("43.0.1", ["2026-04-12", "2026-04-19"]),
        ("44.0.0", ["2026-04-26"]),
        ("44.0.1", ["2026-05-03", "2026-05-10", "2026-05-17"]),
        ("45.0.0", ["2026-05-24", "2026-05-31"]),
        ("45.0.2", ["2026-06-07", "2026-06-14", "2026-06-21", "2026-06-28"]),
        ("46.0.1", ["2026-07-05", "2026-07-12", "2026-07-19", "2026-07-26"]),
        ("47.0.3", ["2026-08-02", "2026-08-09", "2026-08-16", "2026-08-23"]),
        ("48.0.2", ["2026-08-30", "2026-09-06", "2026-09-13", "2026-09-20"]),
        ("49.0.3", ["2026-09-27", "2026-10-04", "2026-10-11", "2026-10-18"]),
        ("50.0.1", ["2026-10-25", "2026-11-01", "2026-11-08", "2026-11-15"]),
        ("51.0.1", ["2026-11-22", "2026-11-29", "2026-12-06"]),
    ],
    "wasmer-singlepass": [
        ("6.1.0", ["2025-12-07", "2025-12-14", "2025-12-21", "2025-12-28", "2026-01-04", "2026-01-11", "2026-01-18", "2026-01-25"]),
        ("7.0.0", ["2026-02-01"]),
        ("7.0.1", ["2026-02-08", "2026-02-15", "2026-02-22", "2026-03-01", "2026-03-08", "2026-03-15", "2026-03-22"]),
        ("7.1.0", ["2026-03-29", "2026-04-05", "2026-04-12", "2026-04-19", "2026-04-26", "2026-05-03", "2026-05-10", "2026-05-17", "2026-05-24", "2026-05-31", "2026-06-07", "2026-06-14", "2026-06-21", "2026-06-28"]),
        ("7.2.1", ["2026-07-05", "2026-07-12", "2026-07-19", "2026-07-26"]),
        ("7.3.0", ["2026-08-02", "2026-08-09", "2026-08-16", "2026-08-23", "2026-08-30"]),
        ("7.4.2", ["2026-09-06", "2026-09-13", "2026-09-20", "2026-09-27", "2026-10-04", "2026-10-11"]),
        ("7.5.0", ["2026-10-18", "2026-10-25", "2026-11-01", "2026-11-08", "2026-11-15", "2026-11-22", "2026-11-29", "2026-12-06"]),
    ],
    "chicory": [
        ("1.6.0", ["2025-12-07"]),
        ("1.6.1", ["2025-12-14", "2025-12-21", "2025-12-28", "2026-01-04", "2026-01-11", "2026-01-18", "2026-01-25", "2026-02-01", "2026-02-08", "2026-02-15", "2026-02-22"]),
        ("1.7.2", ["2026-03-01"]),
        ("1.7.3", ["2026-03-08", "2026-03-15", "2026-03-22"]),
        ("1.7.5", ["2026-03-29", "2026-04-05", "2026-04-12", "2026-04-19", "2026-04-26", "2026-05-03", "2026-05-10", "2026-05-17", "2026-05-24", "2026-05-31", "2026-06-07", "2026-06-14", "2026-06-21", "2026-06-28", "2026-07-05", "2026-07-12", "2026-07-19", "2026-07-26", "2026-08-02", "2026-08-09", "2026-08-16", "2026-08-23", "2026-08-30", "2026-09-06", "2026-09-13", "2026-09-20", "2026-09-27", "2026-10-04", "2026-10-11", "2026-10-18", "2026-10-25", "2026-11-01", "2026-11-08", "2026-11-15", "2026-11-22", "2026-11-29", "2026-12-06"]),
    ],
    "wasmedge": [
        ("0.15.0", ["2025-12-07", "2025-12-14", "2025-12-21", "2025-12-28"]),
        ("0.16.0", ["2026-01-04"]),
        ("0.16.1", ["2026-01-11", "2026-01-18", "2026-01-25", "2026-02-01", "2026-02-08", "2026-02-15", "2026-02-22", "2026-03-01", "2026-03-08", "2026-03-15", "2026-03-22", "2026-03-29", "2026-04-05", "2026-04-12"]),
        ("0.16.2", ["2026-04-19", "2026-04-26", "2026-05-03"]),
        ("0.16.3", ["2026-05-10", "2026-05-17"]),
        ("0.17.0", ["2026-05-24", "2026-05-31", "2026-06-07", "2026-06-14", "2026-06-21", "2026-06-28", "2026-07-05"]),
        ("0.17.1", ["2026-07-12", "2026-07-19", "2026-07-26", "2026-08-02", "2026-08-09", "2026-08-16", "2026-08-23", "2026-08-30", "2026-09-06", "2026-09-13", "2026-09-20", "2026-09-27"]),
        ("0.17.2", ["2026-10-04"]),
        ("0.18.0", ["2026-10-11", "2026-10-18"]),
        ("0.18.1", ["2026-10-25", "2026-11-01", "2026-11-08", "2026-11-15", "2026-11-22", "2026-11-29", "2026-12-06"]),
    ],
    "wasm2c": [
        ("1.0.39", ["2025-12-07", "2025-12-14", "2025-12-21", "2025-12-28", "2026-01-04", "2026-01-11", "2026-01-18", "2026-01-25", "2026-02-01", "2026-02-08", "2026-02-15", "2026-02-22", "2026-03-01", "2026-03-08"]),
        ("1.0.40", ["2026-03-15", "2026-03-22", "2026-03-29", "2026-04-05", "2026-04-12", "2026-04-19", "2026-04-26", "2026-05-03"]),
        ("1.0.41", ["2026-05-10", "2026-05-17", "2026-05-24", "2026-05-31", "2026-06-07", "2026-06-14", "2026-06-21", "2026-06-28", "2026-07-05", "2026-07-12", "2026-07-19", "2026-07-26", "2026-08-02", "2026-08-09", "2026-08-16", "2026-08-23", "2026-08-30", "2026-09-06", "2026-09-13"]),
        ("1.0.42", ["2026-09-20", "2026-09-27", "2026-10-04", "2026-10-11", "2026-10-18", "2026-10-25", "2026-11-01", "2026-11-08", "2026-11-15", "2026-11-22", "2026-11-29", "2026-12-06"]),
    ],
    "wasm2go": [
        ("v0.4.7",  ["2026-05-31"]),
        ("v0.4.8",  ["2026-06-07"]),
        ("v0.4.10", ["2026-06-14", "2026-06-21", "2026-06-28"]),
        ("v0.4.11", ["2026-07-05", "2026-07-12", "2026-07-19", "2026-07-26", "2026-08-02", "2026-08-09", "2026-08-16", "2026-08-23", "2026-08-30", "2026-09-06", "2026-09-13"]),
        ("v0.4.13", ["2026-09-20"]),
        ("v0.4.15", ["2026-09-27"]),
        ("v0.4.16", ["2026-10-04"]),
        ("v0.4.17", ["2026-10-11"]),
        ("v0.4.19", ["2026-10-18", "2026-10-25", "2026-11-01", "2026-11-08"]),
        ("v0.4.21", ["2026-11-15", "2026-11-22"]),
        ("v0.4.24", ["2026-11-29", "2026-12-06"]),
    ],
    "zwasm": [
        ("v1.1.0",  ["2026-02-22"]),
        ("v1.2.0",  ["2026-03-01"]),
        ("v1.5.0",  ["2026-03-08"]),
        ("v1.6.0",  ["2026-03-15"]),
        ("v1.6.1",  ["2026-03-22", "2026-03-29"]),
        ("v1.7.0",  ["2026-04-05", "2026-04-12", "2026-04-19"]),
        ("v1.11.0", ["2026-04-26", "2026-05-03", "2026-05-10", "2026-05-17", "2026-05-24", "2026-05-31", "2026-06-07", "2026-06-14", "2026-06-21", "2026-06-28"]),
        ("v2.0.0",  ["2026-07-05"]),
        ("v2.2.0",  ["2026-07-12"]),
        ("v2.3.0",  ["2026-07-19", "2026-07-26", "2026-08-02"]),
        ("v2.4.1",  ["2026-08-09"]),
        ("v2.5.0",  ["2026-08-16", "2026-08-23", "2026-08-30"]),
        ("v2.6.0",  ["2026-09-06", "2026-09-13"]),
        ("v2.7.0",  ["2026-09-20", "2026-09-27", "2026-10-04", "2026-10-11", "2026-10-18", "2026-10-25"]),
        ("v2.9.0",  ["2026-11-01"]),
        ("v2.10.0", ["2026-11-08"]),
        ("v2.12.0", ["2026-11-15"]),
        ("v2.12.1", ["2026-11-22", "2026-11-29"]),
        ("v2.12.2", ["2026-12-06"]),
    ],
    "v8": [
        ("v25.2.1",  ["2025-12-07", "2025-12-14", "2025-12-21", "2025-12-28", "2026-01-04", "2026-01-11"]),
        ("v25.3.0",  ["2026-01-18"]),
        ("v25.4.0",  ["2026-01-25"]),
        ("v25.5.0",  ["2026-02-01"]),
        ("v25.6.0",  ["2026-02-08"]),
        ("v25.6.1",  ["2026-02-15", "2026-02-22"]),
        ("v25.7.0",  ["2026-03-01"]),
        ("v25.8.0",  ["2026-03-08"]),
        ("v25.8.1",  ["2026-03-15", "2026-03-22"]),
        ("v25.8.2",  ["2026-03-29"]),
        ("v25.9.0",  ["2026-04-05", "2026-04-12", "2026-04-19", "2026-04-26", "2026-05-03"]),
        ("v26.1.0",  ["2026-05-10", "2026-05-17"]),
        ("v26.2.0",  ["2026-05-24", "2026-05-31"]),
        ("v26.3.0",  ["2026-06-07", "2026-06-14"]),
        ("v26.3.1",  ["2026-06-21"]),
        ("v26.4.0",  ["2026-06-28", "2026-07-05"]),
        ("v26.5.0",  ["2026-07-12", "2026-07-19", "2026-07-26"]),
        ("v26.5.1",  ["2026-08-02"]),
        ("v26.7.0",  ["2026-08-09", "2026-08-16", "2026-08-23"]),
        ("v26.8.1",  ["2026-08-30", "2026-09-06"]),
        ("v26.8.2",  ["2026-09-13"]),
        ("v26.9.0",  ["2026-09-20"]),
        ("v26.10.0", ["2026-09-27", "2026-10-04"]),
        ("v26.11.1", ["2026-10-11"]),
        ("v26.12.0", ["2026-10-18"]),
        ("v26.12.1", ["2026-10-25"]),
        ("v26.13.0", ["2026-11-01", "2026-11-08"]),
        ("v26.13.1", ["2026-11-15", "2026-11-22", "2026-11-29"]),
        ("v26.14.0", ["2026-12-06"]),
    ],
    "graalwasm": [
        ("25.0.1",     ["2025-12-07", "2025-12-14", "2025-12-21", "2025-12-28", "2026-01-04", "2026-01-11", "2026-01-18"]),
        ("25.0.2",     ["2026-01-25", "2026-02-01", "2026-02-08", "2026-02-15", "2026-02-22", "2026-03-01", "2026-03-08", "2026-03-15", "2026-03-22", "2026-03-29", "2026-04-05", "2026-04-12", "2026-04-19"]),
        ("25.0.3",     ["2026-04-26", "2026-05-03", "2026-05-10", "2026-05-17", "2026-05-24", "2026-05-31", "2026-06-07", "2026-06-14", "2026-06-21", "2026-06-28"]),
        ("25.1.3",     ["2026-07-05", "2026-07-12", "2026-07-19", "2026-07-26"]),
        ("25.2.4",     ["2026-08-02", "2026-08-09", "2026-08-16"]),
        ("25.3.4.1",   ["2026-08-23", "2026-08-30", "2026-09-06", "2026-09-13", "2026-09-20"]),
        ("25.4.4.1.1", ["2026-09-27", "2026-10-04", "2026-10-11", "2026-10-18", "2026-10-25", "2026-11-01"]),
        ("25.5.5.0.3", ["2026-11-08", "2026-11-15", "2026-11-22"]),
        ("25.6.5.1",   ["2026-11-29", "2026-12-06"]),
    ],
    "spidermonkey": [
        ("145.0", ["2025-12-07"]),
        ("146.0", ["2025-12-14", "2025-12-21", "2025-12-28", "2026-01-04", "2026-01-11"]),
        ("147.0", ["2026-01-18", "2026-01-25", "2026-02-01", "2026-02-08", "2026-02-15", "2026-02-22"]),
        ("148.0", ["2026-03-01", "2026-03-08", "2026-03-15", "2026-03-22"]),
        ("149.0", ["2026-03-29", "2026-04-05", "2026-04-12", "2026-04-19"]),
        ("150.0", ["2026-04-26", "2026-05-03", "2026-05-10", "2026-05-17"]),
        ("151.0", ["2026-05-24", "2026-05-31", "2026-06-07", "2026-06-14"]),
        ("152.0", ["2026-06-21", "2026-06-28", "2026-07-05", "2026-07-12", "2026-07-19"]),
        ("153.0", ["2026-07-26", "2026-08-02", "2026-08-09", "2026-08-16"]),
        ("154.0", ["2026-08-23", "2026-08-30"]),
        ("155.0", ["2026-09-06", "2026-09-13"]),
        ("156.0", ["2026-09-20", "2026-09-27"]),
        ("157.0", ["2026-10-04", "2026-10-11"]),
        ("158.0", ["2026-10-18", "2026-10-25"]),
        ("159.0", ["2026-11-01", "2026-11-08"]),
        ("160.0", ["2026-11-15", "2026-11-22"]),
        ("161.0", ["2026-11-29", "2026-12-06"]),
    ],
    "w2c2": [
        ("2a31254683", ["2025-12-07", "2025-12-14", "2025-12-21", "2025-12-28", "2026-01-04", "2026-01-11", "2026-01-18", "2026-01-25", "2026-02-01", "2026-02-08", "2026-02-15", "2026-02-22", "2026-03-01", "2026-03-08", "2026-03-15", "2026-03-22", "2026-03-29", "2026-04-05", "2026-04-12", "2026-04-19", "2026-04-26", "2026-05-03", "2026-05-10", "2026-05-17", "2026-05-24", "2026-05-31", "2026-06-07", "2026-06-14", "2026-06-21", "2026-06-28", "2026-07-05", "2026-07-12", "2026-07-19", "2026-07-26"]),
        ("5f1ece4e5f", ["2026-08-02", "2026-08-09", "2026-08-16", "2026-08-23", "2026-08-30", "2026-09-06", "2026-09-13"]),
        ("700f556539", ["2026-09-20", "2026-09-27", "2026-10-04", "2026-10-11", "2026-10-18", "2026-10-25", "2026-11-01", "2026-11-08"]),
        ("bc3fd9ac23", ["2026-11-15", "2026-11-22", "2026-11-29", "2026-12-06"]),
    ],
    "wizard": [
        ("04dd54a3cb", ["2025-12-07", "2025-12-14", "2025-12-21", "2025-12-28", "2026-01-04", "2026-01-11", "2026-01-18", "2026-01-25"]),
        ("958c6ad5dc", ["2026-02-01", "2026-02-08", "2026-02-15", "2026-02-22", "2026-03-01", "2026-03-08", "2026-03-15", "2026-03-22", "2026-03-29"]),
        ("02d2702c71", ["2026-04-05", "2026-04-12", "2026-04-19", "2026-04-26", "2026-05-03", "2026-05-10", "2026-05-17", "2026-05-24", "2026-05-31"]),
        ("719aab44a8", ["2026-06-07", "2026-06-14", "2026-06-21", "2026-06-28", "2026-07-05", "2026-07-12", "2026-07-19", "2026-07-26"]),
        ("675cccb5cb", ["2026-08-02", "2026-08-09", "2026-08-16", "2026-08-23", "2026-08-30", "2026-09-06", "2026-09-13", "2026-09-20", "2026-09-27"]),
        ("1d336ce14b", ["2026-10-04", "2026-10-11", "2026-10-18", "2026-10-25", "2026-11-01", "2026-11-08"]),
        ("030f1c23b9", ["2026-11-15"]),
        ("1fd1e3e6e4", ["2026-11-22", "2026-11-29", "2026-12-06"]),
    ],
    "wavm": [
        ("nightly-2026-04-05", ["2026-04-05", "2026-04-12", "2026-04-19", "2026-04-26", "2026-05-03", "2026-05-10", "2026-05-17", "2026-05-24", "2026-05-31", "2026-06-07", "2026-06-14", "2026-06-21", "2026-06-28", "2026-07-05", "2026-07-12", "2026-07-19", "2026-07-26", "2026-08-02", "2026-08-09", "2026-08-16", "2026-08-23", "2026-08-30", "2026-09-06", "2026-09-13", "2026-09-20", "2026-09-27", "2026-10-04", "2026-10-11", "2026-10-18", "2026-10-25", "2026-11-01", "2026-11-08", "2026-11-15", "2026-11-22", "2026-11-29", "2026-12-06"]),
    ],
    "wago-tinygo": [
        ("v0.1.0-beta.8",  ["2026-06-07", "2026-06-14", "2026-06-21"]),
        ("v0.1.0-beta.9",  ["2026-06-28", "2026-07-05", "2026-07-12"]),
        ("v0.1.0-beta.10", ["2026-07-19", "2026-07-26", "2026-08-02"]),
        ("v0.1.0-beta.11", ["2026-08-09", "2026-08-16", "2026-08-23", "2026-08-30"]),
        ("v0.1.0-beta.12", ["2026-09-06", "2026-09-13", "2026-09-20"]),
        ("v0.1.0-beta.13", ["2026-09-27", "2026-10-04", "2026-10-11", "2026-10-18"]),
        ("v0.1.0-beta.14", ["2026-10-25", "2026-11-01", "2026-11-08", "2026-11-15"]),
        ("v0.1.0-beta.15", ["2026-11-22", "2026-11-29", "2026-12-06"]),
    ],
}

CANONICAL_IDS = {
    "wago": ["wago-railshot"],
    "wago-tinygo": ["wago-tinygo"],
    "wazero": ["wazero-compiler"],
    "wazy": ["wazy-compiler"],
    "wasmtime": ["wasmtime-cranelift"],
    "wasmtime-winch": ["wasmtime-winch"],
    "wasmer": ["wasmer-cranelift"],
    "wasmer-singlepass": ["wasmer-singlepass"],
    "wasmi": ["wasmi-interpreter"],
    "submilli": ["submilli-interpreter"],
    "wamr": ["wamr-interpreter"],
    "wasm3": ["wasm3-interpreter"],
    "chicory": ["chicory-interpreter"],
    "wasmedge": ["wasmedge-interpreter"],
    "wasm2c": ["wasm2c-cc"],
    "wasm2go": ["wasm2go-go"],
    "zwasm": ["zwasm-jit", "zwasm-interpreter"],
    "v8": ["v8-default", "v8-turbofan", "v8-liftoff"],
    "graalwasm": ["graalwasm-truffle-jit"],
    "spidermonkey": ["spidermonkey-default", "spidermonkey-ion"],
    "w2c2": ["w2c2-cc"],
    "wizard": ["wizard-spc", "wizard-fast-int"],
    "wavm": ["wavm-llvm-jit"],
}


def run(cmd, cwd=None, env=None, check=True):
    print("  $", " ".join(cmd), flush=True)
    return subprocess.run(cmd, cwd=cwd, env=env, check=check)


def build_tag_adapter(engine, tag, src_adapters_dir, tmp_adapters_dir, sys_name, arch):
    """Copy adapters/<adapter_dir> into tmp_adapters_dir/<adapter_dir>, pin to tag, and build. Returns (env_overrides, run_engines)."""
    base_dir = {
        "wasmtime-winch": "wasmtime",
        "wasmer-singlepass": "wasmer",
        "wago-tinygo": "wago",
    }.get(engine, engine)
    dst = os.path.join(tmp_adapters_dir, base_dir)
    os.makedirs(tmp_adapters_dir, exist_ok=True)
    cat = os.path.join(src_adapters_dir, "features-catalog.json")
    if os.path.exists(cat):
        shutil.copy2(cat, os.path.join(tmp_adapters_dir, "features-catalog.json"))
    shutil.copytree(
        os.path.join(src_adapters_dir, base_dir),
        dst,
        ignore=shutil.ignore_patterns("bin", "target", ".src", ".build", "lib"),
    )
    env = os.environ.copy()
    extra_paths = []
    if sys_name == "darwin" and os.path.isdir("/opt/homebrew/opt/openjdk@25/bin"):
        extra_paths.append("/opt/homebrew/opt/openjdk@25/bin")
    if sys_name == "linux" and os.path.isdir("/usr/local/go/bin"):
        extra_paths.append("/usr/local/go/bin")
    if sys_name == "linux" and os.path.isdir("/usr/lib/jvm/java-21-openjdk-amd64/bin"):
        extra_paths.append("/usr/lib/jvm/java-21-openjdk-amd64/bin")
    home = os.path.expanduser("~")
    if os.path.isdir(os.path.join(home, ".cargo", "bin")):
        extra_paths.append(os.path.join(home, ".cargo", "bin"))
    if extra_paths:
        env["PATH"] = os.pathsep.join(extra_paths) + os.pathsep + env.get("PATH", "")
    run_engines = CANONICAL_IDS[engine]

    if base_dir == "wago":
        env["WASMFYI_WAGO_REF"] = tag
        if sys_name == "linux":
            env["GOTOOLCHAIN"] = "go1.27.1"
        run(["bash", "build.sh"], cwd=dst, env=env)
    elif base_dir == "wazero":
        gomod = open(os.path.join(dst, "go.mod")).read()
        gomod = re.sub(r"github\.com/tetratelabs/wazero\s+\S+", f"github.com/tetratelabs/wazero {tag}", gomod)
        open(os.path.join(dst, "go.mod"), "w").write(gomod)
        run(["bash", "build.sh"], cwd=dst, env=env)
    elif base_dir == "wazy":
        gomod = open(os.path.join(dst, "go.mod")).read()
        gomod = re.sub(r"github\.com/samyfodil/wazy\s+\S+", f"github.com/samyfodil/wazy {tag}", gomod)
        open(os.path.join(dst, "go.mod"), "w").write(gomod)
        run(["bash", "build.sh"], cwd=dst, env=env)
    elif base_dir in ("wasmtime", "wasmer", "wasmi", "submilli"):
        crate = "submilli-wasm" if base_dir == "submilli" else base_dir
        ct = open(os.path.join(dst, "Cargo.toml")).read()
        ct = re.sub(rf'({crate}\s*=\s*\{{[^}}]*version\s*=\s*")[^"]+(")', rf'\g<1>={tag}\g<2>', ct)
        ct = re.sub(rf'({crate}\s*=\s*")[^"]+(")', rf'\g<1>={tag}\g<2>', ct)
        open(os.path.join(dst, "Cargo.toml"), "w").write(ct)
        rs_path = os.path.join(dst, "src", "main.rs")
        rs = open(rs_path).read()
        rs = re.sub(r'("version"\s*:\s*")[^"]+(")', rf'\g<1>{tag}\g<2>', rs)
        open(rs_path, "w").write(rs)
        lockf = os.path.join(dst, "Cargo.lock")
        if os.path.exists(lockf):
            os.remove(lockf)
        if base_dir == "submilli":
            run(["bash", "build.sh"], cwd=dst, env=env)
        else:
            run(["cargo", "build", "--release"], cwd=dst, env=env)
    elif base_dir == "wamr":
        bs = open(os.path.join(dst, "build.sh")).read()
        bs = re.sub(r'WAMR_VER="[^"]+"', f'WAMR_VER="{tag}"', bs)
        open(os.path.join(dst, "build.sh"), "w").write(bs)
        ac = open(os.path.join(dst, "adapter.c")).read()
        ac = re.sub(r'\\"version\\":\\"[^\\]+\\"', f'\\"version\\":\\"{tag}\\"', ac)
        open(os.path.join(dst, "adapter.c"), "w").write(ac)
        run(["bash", "build.sh"], cwd=dst, env=env)
    elif base_dir == "wasm3":
        bs = open(os.path.join(dst, "build.sh")).read()
        bs = bs.replace("0.9.0", tag)
        open(os.path.join(dst, "build.sh"), "w").write(bs)
        ac = open(os.path.join(dst, "adapter.c")).read()
        ac = re.sub(r'\\"version\\":\\"[^\\]+\\"', f'\\"version\\":\\"{tag}\\"', ac)
        open(os.path.join(dst, "adapter.c"), "w").write(ac)
        run(["bash", "build.sh"], cwd=dst, env=env)
    elif base_dir == "chicory":
        bs = open(os.path.join(dst, "build.sh")).read()
        bs = re.sub(r'VER="[^"]+"', f'VER="{tag}"', bs)
        open(os.path.join(dst, "build.sh"), "w").write(bs)
        jc_path = os.path.join(dst, "ChicoryAdapter.java")
        jc = open(jc_path).read()
        jc = re.sub(r'\\"version\\":\\"[^\\]+\\"', f'\\"version\\":\\"{tag}\\"', jc)
        open(jc_path, "w").write(jc)
        run(["bash", "build.sh"], cwd=dst, env=env)
    elif base_dir == "wasmedge":
        plat = "darwin_arm64" if (sys_name == "darwin" and arch == "arm64") else "ubuntu20.04_x86_64"
        url = f"https://github.com/WasmEdge/WasmEdge/releases/download/{tag}/WasmEdge-{tag}-{plat}.tar.gz"
        we_dir = os.path.join(dst, ".src", "wasmedge")
        os.makedirs(we_dir, exist_ok=True)
        run(["bash", "-c", f'curl -fsSL "{url}" | tar -xz -C "{we_dir}"'], cwd=dst, env=env)
        prefix = we_dir
        if not os.path.isdir(os.path.join(prefix, "include")):
            for sub in os.listdir(we_dir):
                cand = os.path.join(we_dir, sub)
                if os.path.isdir(os.path.join(cand, "include")):
                    prefix = cand
                    break
        env["WASMEDGE_PREFIX"] = prefix
        run(["bash", "build.sh"], cwd=dst, env=env)
    elif base_dir == "wasm2c":
        plat = "macos-arm64" if (sys_name == "darwin" and arch == "arm64") else "linux-x64"
        url = f"https://github.com/WebAssembly/wabt/releases/download/{tag}/wabt-{tag}-{plat}.tar.gz"
        wabt_dir = os.path.join(dst, ".src", "wabt")
        os.makedirs(wabt_dir, exist_ok=True)
        run(["bash", "-c", f'curl -fsSL "{url}" | tar -xz --strip-components=1 -C "{wabt_dir}"'], cwd=dst, env=env)
        env["PATH"] = os.path.join(wabt_dir, "bin") + os.pathsep + env.get("PATH", "")
        env["WASM2C_RT_DIR"] = os.path.join(wabt_dir, "share", "wabt", "wasm2c")
        if sys_name == "linux":
            env["GOTOOLCHAIN"] = "go1.26.0"
        run(["go", "build", "-o", "bin/wasmfyi-wasm2c", "."], cwd=dst, env=env)
    elif base_dir == "wasm2go":
        bin_dir = os.path.join(dst, ".src", "bin")
        os.makedirs(bin_dir, exist_ok=True)
        if sys_name == "linux":
            env["GOTOOLCHAIN"] = "go1.27.1"
        inst_env = env.copy()
        inst_env["GOBIN"] = bin_dir
        run(["go", "install", f"github.com/ncruces/wasm2go@{tag}"], cwd=dst, env=inst_env)
        env["PATH"] = bin_dir + os.pathsep + env.get("PATH", "")
        run(["go", "build", "-o", "bin/wasmfyi-wasm2go", "."], cwd=dst, env=env)
    elif base_dir == "zwasm":
        z_dir = os.path.join(dst, ".src", "zwasm")
        os.makedirs(os.path.dirname(z_dir), exist_ok=True)
        tc_root = os.path.join(home, ".cache", "wasm-fyi", "toolchains")
        if os.path.isdir(tc_root):
            zig_dirs = sorted(
                [os.path.join(tc_root, d) for d in os.listdir(tc_root) if d.startswith("zig-") and os.path.isfile(os.path.join(tc_root, d, "zig"))],
                reverse=True,
            )
            if zig_dirs:
                env["PATH"] = os.pathsep.join(zig_dirs) + os.pathsep + env.get("PATH", "")
        run(["git", "clone", "--depth", "1", "--branch", tag, "https://github.com/zwasm/zwasm.git", z_dir], cwd=dst, env=env)
        bzig = open(os.path.join(z_dir, "build.zig")).read() if os.path.exists(os.path.join(z_dir, "build.zig")) else ""
        if '"static-lib"' in bzig:
            run(["zig", "build", "static-lib", "-Doptimize=ReleaseFast", "-Dcompiler-rt=true"], cwd=z_dir, env=env)
        elif '"lib"' in bzig:
            run(["zig", "build", "lib", "-Doptimize=ReleaseFast"], cwd=z_dir, env=env)
        else:
            run(["zig", "build", "-Doptimize=ReleaseFast"], cwd=z_dir, env=env)
        env["ZWASM_SRC"] = z_dir
        run(["bash", "build.sh"], cwd=dst, env=env)
    elif base_dir == "v8":
        plat = "darwin-arm64" if (sys_name == "darwin" and arch == "arm64") else "linux-x64"
        url = f"https://nodejs.org/dist/{tag}/node-{tag}-{plat}.tar.gz"
        nd_dir = os.path.join(dst, ".src", "node")
        os.makedirs(nd_dir, exist_ok=True)
        run(["bash", "-c", f'curl -fsSL "{url}" | tar -xz --strip-components=1 -C "{nd_dir}"'], cwd=dst, env=env)
        env["PATH"] = os.path.join(nd_dir, "bin") + os.pathsep + env.get("PATH", "")
    elif base_dir == "graalwasm":
        bs = open(os.path.join(dst, "build.sh")).read()
        bs = re.sub(r'VER="[^"]+"', f'VER="{tag}"', bs)
        open(os.path.join(dst, "build.sh"), "w").write(bs)
        jc_path = os.path.join(dst, "GraalWasmAdapter.java")
        jc = open(jc_path).read()
        jc = re.sub(r'\\"version\\":\\"[^\\]+\\"', f'\\"version\\":\\"{tag}\\"', jc)
        open(jc_path, "w").write(jc)
        run(["bash", "build.sh"], cwd=dst, env=env)
    elif base_dir == "spidermonkey":
        plat = "mac" if sys_name == "darwin" else "linux-x86_64"
        url = f"https://archive.mozilla.org/pub/firefox/releases/{tag}/jsshell/jsshell-{plat}.zip"
        sm_dir = os.path.join(dst, ".src", "jsshell")
        os.makedirs(sm_dir, exist_ok=True)
        zip_path = os.path.join(sm_dir, "jsshell.zip")
        run(["curl", "-fsSL", url, "-o", zip_path], cwd=dst, env=env)
        run(["unzip", "-qo", zip_path, "-d", sm_dir], cwd=dst, env=env)
        os.chmod(os.path.join(sm_dir, "js"), 0o755)
        js_path = os.path.join(dst, "adapter.js")
        js_src = open(js_path).read()
        js_src = re.sub(r"version:\s*'[^']+'", f"version: '{tag}'", js_src)
        open(js_path, "w").write(js_src)
        env["PATH"] = sm_dir + os.pathsep + env.get("PATH", "")
        if sys_name == "linux":
            env["LD_LIBRARY_PATH"] = sm_dir + (os.pathsep + env["LD_LIBRARY_PATH"] if env.get("LD_LIBRARY_PATH") else "")
        else:
            env["DYLD_LIBRARY_PATH"] = sm_dir + (os.pathsep + env["DYLD_LIBRARY_PATH"] if env.get("DYLD_LIBRARY_PATH") else "")
    elif base_dir == "w2c2":
        w_dir = os.path.join(dst, ".src", "w2c2")
        os.makedirs(os.path.dirname(w_dir), exist_ok=True)
        run(["git", "clone", "https://github.com/turbolent/w2c2.git", w_dir], cwd=dst, env=env)
        run(["git", "checkout", tag], cwd=w_dir, env=env)
        b_dir = os.path.join(w_dir, "build")
        for cm in (os.path.join(w_dir, "CMakeLists.txt"), os.path.join(w_dir, "w2c2", "CMakeLists.txt")):
            if os.path.exists(cm):
                txt = open(cm).read().replace("-Werror", "")
                open(cm, "w").write(txt)
        run(["cmake", "-B", b_dir, "-DCMAKE_BUILD_TYPE=Release", "-DCMAKE_C_FLAGS=-Wno-error"], cwd=w_dir, env=env)
        run(["cmake", "--build", b_dir, "--target", "w2c2", "-j"], cwd=w_dir, env=env)
        go_path = os.path.join(dst, "main.go")
        go_src = open(go_path).read()
        go_src = re.sub(r'"version":\s*"[^"]+"', f'"version": "{tag}"', go_src)
        open(go_path, "w").write(go_src)
        os.makedirs(os.path.join(dst, "bin"), exist_ok=True)
        if sys_name == "linux":
            env["GOTOOLCHAIN"] = "go1.26.0"
        run(["go", "build", "-o", "bin/wasmfyi-w2c2", "."], cwd=dst, env=env)
        env["PATH"] = os.path.join(b_dir, "w2c2") + os.pathsep + env.get("PATH", "")
        env["W2C2_INCLUDE_DIR"] = os.path.join(w_dir, "w2c2")
    elif base_dir == "wizard":
        if sys_name != "linux" or arch != "amd64":
            raise RuntimeError("wizard requires linux/amd64")
        virgil_cache = "/tmp/wasmfyi-virgil-cache"
        if not os.path.exists(os.path.join(virgil_cache, "bin", "v3c-x86-64-linux")):
            if not os.path.exists(virgil_cache):
                run(["git", "clone", "--depth", "1", "https://github.com/titzer/virgil", virgil_cache], env=env)
            v_env = env.copy()
            v_env["PATH"] = f"{virgil_cache}/bin:{virgil_cache}/bin/dev:" + v_env.get("PATH", "")
            run(["make", f"-j{os.cpu_count() or 4}"], cwd=virgil_cache, env=v_env)
        src_dir = os.path.join(dst, ".src")
        os.makedirs(src_dir, exist_ok=True)
        os.symlink(virgil_cache, os.path.join(src_dir, "virgil"))
        wiz_dir = os.path.join(src_dir, "wizard-engine")
        run(["git", "clone", "https://github.com/titzer/wizard-engine.git", wiz_dir], cwd=dst, env=env)
        run(["git", "checkout", tag], cwd=wiz_dir, env=env)
        run(["bash", "build.sh"], cwd=dst, env=env)
    elif base_dir == "wavm":
        ac_path = os.path.join(dst, "adapter.c")
        ac = open(ac_path).read()
        ac = re.sub(r'\\"version\\":\\"[^\\]+\\"', f'\\"version\\":\\"{tag}\\"', ac)
        open(ac_path, "w").write(ac)
        run(["bash", "build.sh"], cwd=dst, env=env)
    else:
        raise ValueError(f"unsupported history engine: {engine}")
    return env, run_engines


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--engines", default="wago,wazero,wazy,wasm3,wamr,wasmi,submilli,wasmtime,wasmer")
    ap.add_argument("--data", default="data")
    ap.add_argument("--wasmfyi", default="./bin/wasmfyi")
    ap.add_argument("--adapters", default="adapters")
    ap.add_argument("--corpora", default="corpora")
    ap.add_argument("--machine-id", default="")
    ap.add_argument("--lock-script", default="")
    ap.add_argument("--low-priority", action="store_true", help="Yield to other lock holders/waiters before acquiring lock")
    ap.add_argument("--planned-minutes", type=int, default=10)
    ap.add_argument("--launches", type=int, default=10)
    ap.add_argument("--iters", type=int, default=10)
    args = ap.parse_args()

    sys_name = platform.system().lower()
    arch = platform.machine().lower()
    arch = {"x86_64": "amd64", "aarch64": "arm64"}.get(arch, arch)
    mid = args.machine_id or os.environ.get("WASMFYI_MACHINE_ID") or f"{sys_name}-{arch}"

    env = os.environ.copy()
    if args.machine_id:
        env["WASMFYI_MACHINE_ID"] = args.machine_id

    for eng in [e.strip() for e in args.engines.split(",") if e.strip()]:
        if eng not in HISTORY_PLAN:
            print(f"SKIP unknown history engine: {eng}")
            continue
        cids = CANONICAL_IDS[eng]
        for tag, dates in HISTORY_PLAN[eng]:
            missing = [
                d for d in dates
                if any(not os.path.exists(os.path.join(args.data, "results", mid, "history", d, f"{cid}.json.gz")) for cid in cids)
            ]
            if not missing:
                print(f"✓ SKIP {eng}@{tag} ({mid}): all {len(dates)} weekly snapshots already present", flush=True)
                continue

            print(f"\n=== HISTORY BUILD & CAPTURE: {eng}@{tag} ({mid}) -> {len(missing)} week(s) ===", flush=True)
            tmp_dir = tempfile.mkdtemp(prefix=f"wasmfyi-hist-{eng}-{tag}-")
            try:
                tmp_adapters = os.path.join(tmp_dir, "adapters")
                try:
                    build_env, run_engines = build_tag_adapter(eng, tag, args.adapters, tmp_adapters, sys_name, arch)
                except Exception as e:
                    print(f"WARN: build failed for {eng}@{tag}: {e}", flush=True)
                    continue
                if args.machine_id:
                    build_env["WASMFYI_MACHINE_ID"] = args.machine_id

                run_cmd = [
                    os.path.abspath(args.wasmfyi), "run",
                    "-e", ",".join(run_engines),
                    "--adapters", os.path.abspath(tmp_adapters),
                    "--corpora-dir", os.path.abspath(args.corpora),
                    "--data", os.path.abspath(args.data),
                    "--launches", str(args.launches),
                    "--iters", str(args.iters),
                    "--history-dates", ",".join(missing),
                ]
                if args.lock_script:
                    if args.low_priority:
                        free_streak = 0
                        while free_streak < 3:
                            st = subprocess.run(["python3", args.lock_script, "--status"], capture_output=True, text=True)
                            is_free = '"state": "free"' in st.stdout
                            ps = subprocess.run(["pgrep", "-f", "benchmark-lock.py --wait"], capture_output=True, text=True)
                            others_waiting = bool(ps.stdout.strip())
                            if is_free and not others_waiting:
                                free_streak += 1
                            else:
                                free_streak = 0
                                print("  [low-priority] yielding Mac lock to higher-priority work...", flush=True)
                            if free_streak < 3:
                                time.sleep(5)
                    lock_cmd = ["python3", args.lock_script, "--wait"]
                    if sys_name == "darwin":
                        lock_cmd += ["--planned-minutes", str(args.planned_minutes)]
                    lock_cmd += ["--owner", f"wasm.fyi: history {eng}@{tag} ({mid})", "--"] + run_cmd
                    run(lock_cmd, env=build_env, check=False)
                    if args.low_priority:
                        time.sleep(20)
                    elif sys_name == "linux":
                        time.sleep(10)
                else:
                    run(run_cmd, env=build_env, check=False)
            finally:
                # Immediately delete SDK build tree when done!
                shutil.rmtree(tmp_dir, ignore_errors=True)
                print(f"  cleaned SDK build dir {tmp_dir}", flush=True)


if __name__ == "__main__":
    main()
