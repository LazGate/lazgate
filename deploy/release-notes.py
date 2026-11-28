#!/usr/bin/env python3
"""Build bilingual release notes from the changelog sections matching a tag."""

import argparse
from pathlib import Path
import re


def section(text: str, version: str) -> str:
    heading = f"## {version}"
    lines = text.splitlines()
    matches = [i for i, line in enumerate(lines) if line == heading]
    if len(matches) != 1:
        raise ValueError(f"Expected exactly one {heading!r} section")
    start = matches[0] + 1
    end = next((i for i in range(start, len(lines)) if lines[i].startswith("## ")), len(lines))
    body = "\n".join(lines[start:end]).strip()
    if not body:
        raise ValueError(f"Empty changelog section for {version}")
    return body


def release_notes(root: Path, tag: str) -> str:
    if not re.fullmatch(r"v\d+\.\d+\.\d+(?:[.-][a-zA-Z0-9.-]+)?", tag):
        raise ValueError("Expected a release tag such as v0.1.1")
    version = tag[1:]
    english = section((root / "CHANGELOG.md").read_text(encoding="utf-8"), version)
    russian = section((root / "CHANGELOG.ru.md").read_text(encoding="utf-8"), version)
    return f"## English\n\n{english}\n\n---\n\n## Русский\n\n{russian}\n"


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--tag", required=True)
    parser.add_argument("--output", type=Path, required=True)
    args = parser.parse_args()
    try:
        notes = release_notes(Path(__file__).resolve().parents[1], args.tag)
    except ValueError as error:
        parser.error(str(error))
    args.output.parent.mkdir(parents=True, exist_ok=True)
    args.output.write_text(notes, encoding="utf-8")


if __name__ == "__main__":
    main()
