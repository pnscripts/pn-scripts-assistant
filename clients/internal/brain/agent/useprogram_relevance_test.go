package agent

import (
	"testing"

	"pn-scripts-assistant/internal/brain/llm"
)

/*
 * A request to do something to a file with a program is offered
 * use_program, in English and in Bulgarian; talk that asks for nothing of
 * the sort is not, in either. Without its cues the tool was never offered
 * to a small model, which then answered that it cannot resize pictures.
 */
func TestARequestForAProgramIsOfferedUseProgram(t *testing.T) {
	all := append(machineTools(), llm.ToolSpec{Name: "use_program"})

	for _, asked := range []string{
		"Resize /home/you/photo.jpg to 800 pixels wide and save it as a PNG",
		"Convert letter.odt to a PDF please",
		"Save report.docx as a PDF",
		"Use ffmpeg to make song.wav an mp3",
		"Make the picture 1200 pixels wide with GIMP",
		"Преоразмери снимката photo.jpg до 800 пиксела",
		"Конвертирай писмо.odt в PDF",
		"Преобразувай song.wav в mp3",
		"Запиши договор.docx като PDF",
		"Направи снимката широка 1200 пиксела",
		"ПРЕОРАЗМЕРИ снимката, моля.",
	} {
		if !offered(Choosing{}.choose(all, asked, nil))["use_program"] {
			t.Errorf("use_program was withheld from %q, which plainly asks for it", asked)
		}
	}

	for _, chat := range []string{
		"Say hello in four words.",
		"good evening",
		"how are you today",
		"Здравей, как си днес?",
		"Какво е времето утре?",
		"Разкажи ми за морето.",
		"Той купи нов телефон вчера.",
	} {
		if offered(Choosing{}.choose(all, chat, nil))["use_program"] {
			t.Errorf("use_program was offered for %q, which asks for nothing of the sort", chat)
		}
	}
}
