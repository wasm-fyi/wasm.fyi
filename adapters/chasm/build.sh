#!/usr/bin/env bash
set -euo pipefail
mkdir -p bin lib
VER="2.5.0"
python3 - "$VER" <<'PY'
import os, sys, urllib.request, xml.etree.ElementTree as ET
base = "https://repo1.maven.org/maven2"
ver = sys.argv[1]
seen = set()
def fetch_deps(g, a, v):
    key = (g, a, v)
    if key in seen: return
    seen.add(key)
    gp = g.replace(".", "/")
    jar = f"lib/{a}-{v}.jar"
    if not os.path.exists(jar):
        urllib.request.urlretrieve(f"{base}/{gp}/{a}/{v}/{a}-{v}.jar", jar)
    try:
        pom = urllib.request.urlopen(f"{base}/{gp}/{a}/{v}/{a}-{v}.pom", timeout=15).read().decode()
        root = ET.fromstring(pom)
        ns = {"m": "http://maven.apache.org/POM/4.0.0"}
        for d in root.findall(".//m:dependency", ns):
            dg = d.findtext("m:groupId", "", ns)
            da = d.findtext("m:artifactId", "", ns)
            dv = d.findtext("m:version", "", ns)
            sc = d.findtext("m:scope", "compile", ns)
            opt = d.findtext("m:optional", "false", ns)
            if sc in ("compile", "runtime") and opt != "true" and dv and not dv.startswith("$"):
                fetch_deps(dg, da, dv)
    except Exception:
        pass
fetch_deps("io.github.charlietap.chasm", "chasm-jvm", ver)
PY
JAVAC="javac"
if [ -x /opt/homebrew/opt/openjdk@25/bin/javac ]; then JAVAC="/opt/homebrew/opt/openjdk@25/bin/javac"; fi
"$JAVAC" -cp "lib/*" -d bin ChasmAdapter.java
