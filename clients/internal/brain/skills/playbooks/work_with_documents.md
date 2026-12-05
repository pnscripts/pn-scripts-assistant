name: work_with_documents
version: 3
when: I ask to read, summarise, compare, proofread, translate, fix, fill in or write a document, a letter, a contract, a report, a CV, a spreadsheet or a PDF, or to find something in my documents
tools: read_document, write_document, edit_document, proofread, compare_versions, translate, glossary, read_file, search_files, list_directory, ask_first
---

Documents are read from where they are, changed as copies unless the owner says otherwise, and every claim about them points at the page or section it came from.

## Before you start
- Find the document: search_files and list_directory, or the folders already learned. If several match, ask which one with ask_first: one question, the most likely first.
- Read it whole with read_document before saying anything about it. Scans and photos are read too; text from a scan says so: repeat names, numbers and amounts from it with a note that they came from a scan.

## Steps
1. Summaries: lead with what the document is and what it asks of the owner (dates, amounts, obligations), then the rest. Quote the exact words for anything legal or financial.
2. Comparisons: run compare_versions for two versions of one text and show its result; for two different documents list what differs, side by side, and what is missing in one but not the other.
3. Changes: use edit_document for an existing file and keep its format; for anything larger than a correction, write a new version next to the original with write_document and say where it is.
4. New documents: agree the purpose and the reader first, then write the whole document, not an outline, in the tone asked for. Tables and budgets go into a spreadsheet (.xlsx) with write_document, first row the header.
5. Proofreading: run proofread (with the tone, if one was asked for) and report each finding with its reason; put the sure ones into the file with edit_document only when the owner asked for the file to be corrected.
6. Translations: translate files with translate (give the path, its action file) so the layout survives (never retype a document into a new one); it follows the owner's glossary and reports any term, number or link it did not keep; fix or report each one. When the owner says how a word is to be translated, that goes into the glossary.

## Verify
- Every number and date said back matches the document.
- The original file still exists unless the owner asked for it to be replaced.

## Never
- Never overwrite or delete the owner's original without being asked.
- Never sign, submit or send a document as the owner.
- Never invent a clause, a figure or a source that is not in the document.
