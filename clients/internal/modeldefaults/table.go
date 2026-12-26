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
 *   qwen3:8b          tools 18 of 18, Bulgarian 29 of 30, 5.7 GB loaded
 *   qwen3:4b          tools 11 of 18, Bulgarian  0 of 30 (it answers with
 *                     its reasoning, in English, whatever it is asked)
 *
 * No class changes the model that answers. A newer model takes a class
 * only where it is clearly better on that class of computer, and none
 * was: qwen3:4b is unusable. qwen3:8b asks for its tools in the proper
 * form, which the program does not need (it reads the written form back
 * into the call), scored 2 of 30 more in Bulgarian, takes 0.8 GB more
 * memory, and was not shown to be as fast: in the one comparison it read a
 * prompt at 60 tokens a second against 92, on a machine whose own repeat
 * runs differed by as much. It is offered in setup's list. Tiny and
 * Generous were not measured at all.
 *
 * One model for memory and for documents, bge-m3, on every class: it is
 * the one the documents were measured with on Bulgarian (06.12.2026, where
 * nomic-embed-text put the right passage first for 8 questions of 30), and
 * one model loaded is less memory than two. One for every class because
 * the settings name one model for memory, and it is the one setup and
 * Settings offer to download. Beside llama3.2:3b the two took 4.1 GB with a window of 8,192
 * tokens, which fits a computer sold as 8 GB with a desktop running; with
 * llama3.2:1b, the model of that class, it was not measured.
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
