package modeldefaults

/*
 * The table: one row for each class of computer.
 *
 * Measured on 14.12.2026 on four processor threads with no graphics card
 * and 31 GB of memory (Ollama 0.34.0, three runs each, the median; the
 * whole of it is in docs/decisions/0012-default-models-for-1.6.md):
 *
 *   llama3.2:3b       tools 17 of 18, Bulgarian 22 of 30, 2.4 GB loaded
 *   qwen2.5-coder:7b  every one of its 12 tool calls right, and written
 *                     out as text the program reads back into the call,
 *                     Bulgarian 27 of 30, 4.8 GB loaded
 *   qwen3:8b          tools 18 of 18, Bulgarian 29 of 30, 5.7 GB loaded,
 *                     and a third slower at reading than the model above
 *   qwen3:4b          tools 11 of 18, Bulgarian  0 of 30 (it answers with
 *                     its reasoning, in English, whatever it is asked)
 *
 * No class changes the model that answers. A newer model takes a class
 * only where it is clearly better on that class of computer, and none
 * was: qwen3:4b is unusable, and qwen3:8b asks for its tools in the proper
 * form but reads a prompt a third slower than qwen2.5-coder:7b, on a
 * computer where reading the prompt is most of the wait. It is offered in
 * setup's list. Tiny and Generous were not measured at all.
 *
 * One model for memory and for documents, bge-m3, on every class: it is
 * the one the documents were measured with on Bulgarian (06.12.2026, where
 * nomic-embed-text put the right passage first for 8 questions of 30), and
 * one model loaded is less memory than two. One for every class because
 * the settings name one model for memory and a start fetches the one they
 * name. Beside llama3.2:3b it was measured to fit a computer of 8 GB; under
 * 8 GB it was not measured.
 */
var table = []Default{
	{
		Class: Tiny, Chat: "llama3.2:1b", ChatSize: "~1.3GB", ChatGB: 1.3,
		Speed:    "the only size that fits comfortably here",
		Embedder: DocumentEmbedder, EmbedderSize: "1.2GB",
	},
	{
		Class: Small, Chat: "llama3.2:3b", ChatSize: "~2GB", ChatGB: 2.0,
		Speed:    "slow on CPU, but workable",
		Embedder: DocumentEmbedder, EmbedderSize: "1.2GB",
	},
	{
		Class: Capable, Chat: "qwen2.5-coder:7b", ChatSize: "~4.7GB", ChatGB: 4.7,
		Speed:    "slower on a processor, and better in Bulgarian",
		Embedder: DocumentEmbedder, EmbedderSize: "1.2GB",
	},
	{
		Class: Generous, Chat: "qwen2.5:7b", ChatSize: "~4.7GB", ChatGB: 4.7,
		Speed:    "fast on your GPU",
		Embedder: DocumentEmbedder, EmbedderSize: "1.2GB",
	},
}
