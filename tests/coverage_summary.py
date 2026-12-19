"""Check the full-tool Linux matrices and write their results to the CI summary."""
import json
from pathlib import Path
import sys

events, profile = map(Path, sys.argv[1:3])
local = sys.argv[3:] == ["--local"]
passed = set()
with events.open() as stream:
    for line in stream:
        event = json.loads(line)
        if event.get("Action") == "fail":
            raise SystemExit(f"Failed test: {event.get('Test', event['Package'])}")
        if not local and event.get("Action") == "skip":
            raise SystemExit(f"Unexpected skip in full integration run: {event.get('Test', event['Package'])}")
        if event.get("Action") == "pass" and "Test" in event:
            passed.add(event["Test"])

print("### Conversion matrices\n")
print("| Suite | Expected | Passed |")
print("|---|---:|---:|")
for kind, formats in {
        "Audio": "mp3 wav ogg flac m4a aac",
        "Video": "mp4 avi mkv webm gif mov",
        "Image": "jpg jpeg png webp",
}.items():
    prefix = f"Test{kind}Converter_Convert_Integration_Exhaustive/"
    expected = {f"{prefix}.{src}->.{dst}_({quality})"
                for src in formats.split() for dst in formats.split()
                for quality in ("High", "Balanced", "Low")}
    actual = {name for name in passed if name.startswith(prefix)}
    if actual != expected:
        raise SystemExit(f"{kind}: missing {sorted(expected - actual)}, unexpected {sorted(actual - expected)}")
    print(f"| {kind} | {len(expected)} | {len(actual)} |")

# Compare against a separately reviewed list, independent of menu generation.
routes = set()
for line in (Path(__file__).resolve().parents[1] / "internal/converter/testdata/routes.txt").read_text().splitlines():
    src, *targets = line.split()
    routes.update(f"{src}->{dst}" for dst in targets)
if len(routes) != 154:
    raise SystemExit("Review the route count and update the documented matrix")
negative = {n.split("/")[1] for n in passed if n.startswith("TestRouteContract/")}
positive = set()
external_books = set()
for name in passed:
    if name.startswith(("TestContentRoute/", "TestBuiltinDocumentRoute/")):
        positive.add(name.split("/")[1])
    elif name.startswith("TestAdvertisedEbookConversions/") and name.count("/") == 2:
        _, src, dst = name.split("/")
        external_books.add(f"{src}->{dst}")
    elif "_Convert_Integration_Exhaustive/" in name:
        positive.add(name.split("/")[1].split("_")[0])
positive.update(external_books)
if negative != routes or (not local and (routes - positive or len(external_books) != 49)):
    raise SystemExit(f"Missing successful routes {sorted(routes-positive)}, negative mismatch {negative ^ routes}, ebook routes {len(external_books)}")
for name in ("TestUnicodeBook", "TestMediaPreservation", "TestPreflightAndPublication",
             "TestInvalidEngineOutput", "TestBatchBudgetAndCancellation", "TestWebMAlphaAndMotion",
             "TestAdvancedVideo", "TestAdvancedAudio", "TestGIFVariableDelay",
             "TestStrictStreamingTable", "TestProfileRoundTrip", "TestDisplayOrientation"):
    if name not in passed:
        raise SystemExit(f"Missing required test {name}")
print(f"| Positive routes | {len(routes)} | {len(positive & routes)} |")
print(f"| Rejected empty inputs | {len(routes)} | {len(negative)} |")
if local and routes - positive:
    print("Locally unverified routes", ", ".join(sorted(routes - positive)))

covered = total = 0
for line in profile.read_text().splitlines()[1:]:
    _, statements, hits = line.rsplit(" ", 2)
    total += int(statements)
    if int(hits):
        covered += int(statements)
print(f"\nGo statement coverage: **{covered / total:.1%}** ({covered}/{total}).")
