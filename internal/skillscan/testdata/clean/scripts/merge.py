#!/usr/bin/env python3
"""Merge PDF files: merge.py OUT IN..."""
import sys

from pypdf import PdfWriter


def main(argv):
    out, *ins = argv
    writer = PdfWriter()
    for path in ins:
        writer.append(path)
    with open(out, "wb") as f:
        writer.write(f)
    print(f"wrote {out} from {len(ins)} files")


if __name__ == "__main__":
    main(sys.argv[1:])
