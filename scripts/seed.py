"""POST the sample transcripts to a running ConvoPulse API."""
import pathlib
import sys
import urllib.request

API = sys.argv[1] if len(sys.argv) > 1 else "http://localhost:8000"

for path in sorted(pathlib.Path(__file__).with_name("..").joinpath("samples").glob("*.txt")):
    body = {
        "external_ref": f"sample-{path.stem}",
        "channel": "call" if "call" in path.stem else "chat",
        "content": path.read_text(),
    }
    import json
    req = urllib.request.Request(
        f"{API}/v1/transcripts",
        data=json.dumps(body).encode(),
        headers={"Content-Type": "application/json"},
    )
    with urllib.request.urlopen(req) as resp:
        print(path.name, resp.status, resp.read().decode())
