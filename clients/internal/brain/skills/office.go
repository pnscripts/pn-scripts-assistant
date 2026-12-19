package skills

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

/*
 * Skills shared by the office (2.0.0, Business).
 *
 * An office's shared library holds skills beside documents: one text file
 * each. The program brings the believed ones into the brain
 * (<brain>/office/skills, kept there by the Business part, which checks
 * every file against its signed entry before writing it and takes out
 * what the office no longer believes), and this file reads them from
 * there. Nothing here looks at the office folder itself: a skill whose
 * entry is not believed never reaches the mirror, so it is never loaded.
 *
 * They come after what the person wrote, taught or imported: the
 * person's own wins over the office's. And never in the place of one of
 * the program's own: a shared skill named like a built-in playbook, a
 * skill of the pack or a tool is not loaded (reserved.go). They are rationed like imported skills (a few places in a
 * turn), and the person can switch any of them off.
 */

// OfficeFolder is the mirror of the office's shared library in a brain,
// and OfficeSkills the skills in it.
const (
	OfficeFolder = "office"
	OfficeSkills = "skills"
)

// OfficeDir is where the office's skills are kept in a brain.
func OfficeDir(root string) string { return filepath.Join(root, OfficeFolder, OfficeSkills) }

/*
 * Office reads the skills the office shares, sorted by name.
 *
 * A file is either an agent skill (a header between two lines of dashes,
 * with name and description) or one of this program's own (a short header,
 * then a line of dashes). Its name is the header's, or the file's name; a
 * file whose name will not do as a skill's, or that says nothing, is left
 * out. Two files that come to the same name: the first by file name wins.
 */
func Office(root string) ([]Skill, error) { return OfficeWith(root, nil) }

// OfficeWith is Office by a caller that knows the names of the tools:
// a shared skill with one of the program's own names (Reserved) is never
// loaded.
func OfficeWith(root string, isTool func(string) bool) ([]Skill, error) {
	if root == "" {
		return nil, nil
	}

	entries, err := os.ReadDir(OfficeDir(root))
	if os.IsNotExist(err) {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	var out []Skill

	seen := map[string]bool{}

	for _, entry := range entries {
		if entry.IsDir() || !entry.Type().IsRegular() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".md") {
			continue
		}

		raw, err := os.ReadFile(filepath.Join(OfficeDir(root), entry.Name()))
		if err != nil {
			continue
		}

		skill := officeSkill(string(raw), entry.Name())

		if CheckName(skill.Name) != nil || strings.TrimSpace(skill.How) == "" || seen[skill.Name] || Reserved(skill.Name, isTool) {
			continue
		}

		seen[skill.Name] = true
		out = append(out, skill)
	}

	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })

	return out, nil
}

// officeSkill reads one shared skill from its text.
func officeSkill(raw, filename string) Skill {
	base := strings.TrimSuffix(filename, filepath.Ext(filename))

	var skill Skill

	if meta, body := frontMatter(raw); len(meta) > 0 {
		skill = Skill{
			Name: NormaliseName(firstNonEmpty(meta["name"], base)),
			When: strings.Join(strings.Fields(firstNonEmpty(meta["description"], meta["when"])), " "),
			How:  strings.TrimSpace(body),
		}
	} else {
		skill = parse(raw, NormaliseName(base))
		skill.Name = NormaliseName(skill.Name)
	}

	if skill.When == "" {
		skill.When = "the " + strings.ReplaceAll(skill.Name, "_", " ") + " procedure of the office"
	}

	if utf8.RuneCountInString(skill.When) > 600 {
		skill.When = string([]rune(skill.When)[:600])
	}

	if utf8.RuneCountInString(skill.How) > MostRunes {
		skill.How = string([]rune(skill.How)[:MostRunes]) + "\n\n[…shortened]"
	}

	// Never the person's own, whatever the file says of itself.
	skill.Office, skill.Taught, skill.Builtin, skill.Pack, skill.Imported, skill.SourceTime = true, false, false, false, "", 0

	return skill
}
