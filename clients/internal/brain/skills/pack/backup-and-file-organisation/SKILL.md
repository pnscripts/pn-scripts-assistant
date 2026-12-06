---
name: backup-and-file-organisation
description: Set up a clear folder and file naming scheme for documents and photos, plan backups with the 3-2-1 rule, choose what to back up, test a restore, clean duplicates and large files safely and encrypt backups that contain personal data. Use when the user says "my files are a mess", "how should I back up my computer or phone", "I lost files", "my disk is full", "find duplicate photos", "is my backup safe", or asks about external drives, cloud storage or NAS.
---

# Backup and file organisation

Order first, then backup, then cleanup. Nothing is deleted until a backup exists and a restore from it has been tested.

## Steps
1. **Take stock.** Ask: which devices (computer, phone, tablet), roughly how much data, where it lives now (internal disk, cloud, old drives), what would hurt most to lose (documents, family photos, work files, passwords).
2. **Folder scheme.** Few top-level folders, organised by area, then year or topic. Keep it 3 levels deep at most.
   ```
   Documents/
     Home/ (Contracts, Utilities, Insurance)
     Finance/2026/
     Work/ClientName/
     Health/
   Photos/
     2026/2026-07 Seaside holiday/
   Archive/
   ```
3. **Naming rule.** `YYYY-MM-DD topic detail vNN.ext`, for example `2026-03-14 car insurance policy.pdf`. Dates first sort correctly; avoid "final", "new", "copy"; use letters, digits, spaces or hyphens only.
4. **Backup with 3-2-1.** 3 copies of important data, on 2 different kinds of storage, 1 copy off-site (cloud or a drive kept elsewhere). Example: laptop + external drive at home + cloud backup service.
5. **Choose the tools.** Prefer the operating system's built-in backup or a reputable backup app with versioning, so a deleted or encrypted file can be restored from an older version. Sync (a shared cloud folder) is not a backup: deletions sync too. Check the current official guide for the user's system and app.
6. **Schedule.** Automatic and frequent for daily work (daily or continuous), at least monthly for the off-site copy. Disconnect the external drive after the backup to protect it from ransomware.
7. **Test a restore.** Restore a few files and one whole folder to a different place and open them. Repeat every few months and after changing tools.
8. **Encrypt** backups with ID copies, financial, health or client data. Use the tool's encryption or an encrypted drive; store the password in a password manager and a sealed paper copy. A lost key means lost data.
9. **Clean up safely** (only after steps 4 to 7):
   - Find the biggest folders and files first; old videos, installers and downloads are typical.
   - Find duplicates with a tool that compares file content (hash), not just names.
   - Move candidates to a "To delete" folder, wait a few weeks, then delete.
   - Empty the recycle bin only after confirming the backup still holds the files you keep.

## Checklist
- Every important file has 3 copies, 1 off-site.
- Backups run automatically and have versions.
- A restore was tested within the last 3 months.
- Sensitive backups are encrypted and the key is stored safely.
- Phone photos are included (they are often forgotten).

## Pitfalls
- One external drive as the only backup, kept next to the computer.
- Trusting a backup that was never restored.
- Deleting "duplicates" that are actually edited versions.
- Cloud sync mistaken for backup.
- Old drives thrown away without wiping; securely erase or physically destroy them.

## Output
Return a folder and naming scheme for the user's data, a 3-2-1 backup plan (what, where, how often, which kind of tool), a restore test routine, and a safe cleanup plan with the order of steps.
