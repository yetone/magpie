---
name: pdf-tools
description: Extract text and tables from PDF files, merge and split them. Use when the user works with .pdf files.
---

# PDF tools

## Quick start

```python
from pypdf import PdfReader

reader = PdfReader("document.pdf")
for page in reader.pages:
    print(page.extract_text())
```

## Merging

Run the bundled script:

```bash
python scripts/merge.py out.pdf a.pdf b.pdf
```

<!-- markdownlint-disable MD013 -->

For tables, see [reference/tables.md](reference/tables.md). The pypdf
documentation is at https://pypdf.readthedocs.io/en/stable/ if a page
needs more than this.

When you are done, show the user the path of the file you wrote.

Requirements: `pip install pypdf pdfplumber`.
