# Tables

```python
import pdfplumber

with pdfplumber.open("report.pdf") as pdf:
    for table in pdf.pages[0].extract_tables():
        print(table)
```

👩‍💻 Tip: tables that span pages need joining by hand.
