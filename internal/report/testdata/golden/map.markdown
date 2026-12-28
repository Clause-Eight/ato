# Data map

Drafted by ATO test from the code. It is a starting point for the record of processing activities (GDPR Art. 30): review purposes, legal bases and retention periods, which code cannot show. Erasure and retention show whether the code has a path that removes the data, not that it runs.

Categories of personal data: name, special-category/health.

## services/billing

| Recipient | Purpose | Established in the EEA | Where |
|---|---|---|---|
| Stripe | payments | no: check transfers and hosting region | `services/billing/requirements.txt:2` |

Personal data written to logs or telemetry:

- Personal data written to a log (contact) at `services/billing/api.py:9`

## services/clinic

| Store | Categories of personal data | Special categories (Art. 9, 10) | Erasure (Art. 17) | Retention (Art. 5(1)(e)) | Source |
|---|---|---|---|---|---|
| `patients` | name | health | SQL DELETE (`services/clinic/repo.sql:7`) | not determined | `services/clinic/db/001.sql:3` |

| Recipient | Purpose | Established in the EEA | Where |
|---|---|---|---|
| Mistral AI | AI model provider | yes | `services/clinic/notes.py:1` |

| Infrastructure | Service | Regions | In the EEA | Encrypted | Retention | Public | Personal data |
|---|---|---|---|---|---|---|---|
| `aws_s3_bucket.patient_exports` | object-storage | us-east-1 | no | yes | no | no | yes |

## What this map does not cover

ATO read 0 schemas in formats it knows, in 0 files. That something is not listed here is not evidence that there is no personal data.

"Not determined" means that ATO found no code it understands that removes the data, not that there is none.
