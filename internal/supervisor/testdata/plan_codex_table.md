# Tables and links

Some **bold** and _italic_ text with a [link to docs](https://example.com/docs/a) and `inline code`, soft
broken over two lines & with an entity &amp; more.

- [x] Done already
- [ ] Not done
  - nested with ~~struck~~ words
    1. deep one
    2. deep two

| Step | File | Why it is done |
| --- | :---: | ---: |
| Create the table | `refunds/schema.sql` | One row for each booking, so that nobody is paid twice again |
| Claim | [job.py](refunds/job.py) | Nobody pays twice |
