package setup

import (
	"bytes"
	"encoding/json"
	"regexp"
	"sort"
	"strings"
)

/*
 * The wizard in English and Bulgarian.
 *
 * Setup is the first thing anybody sees of this program, and until 1.6 it
 * was in English only: a Bulgarian person met an English wizard in front of
 * a Bulgarian program. Every sentence the wizard's page can show is here, in
 * both languages, side by side, so a sentence changed in one is seen to need
 * changing in the other. Three kinds:
 *
 *   wizardKeyed   what the page itself says, by a name ("w.next"). The page
 *                 asks for it with T(name, values).
 *
 *   wizardSaid    what the program says to the page in English: the names
 *                 and reasons of the parts (package preflight), what may
 *                 leave (llm), the protected places (protect), the checks of
 *                 the last step, what a refusal says, the program's own
 *                 lines in the install log. The page knows them by their
 *                 English, the way status.js of the main page knows the
 *                 lines the server writes, and says the Bulgarian beside it.
 *                 A sentence with a value in it names the value in braces:
 *                 "answering at {url}".
 *
 *   sharedWithTheMainPage (strings_shared.go)   the same, for the sentences
 *                 the main page already has a Bulgarian for.
 *
 * What stays as it is written, in either language: the output of the tools
 * the wizard runs (inside "technical details"), names of programs, models
 * and companies, paths, what a model writes, and what Ollama's own library
 * says about a model.
 */
var wizardKeyed = map[string][2]string{
	// The frame: the title, the greeting, the switch, the buttons below.
	"w.title":      {"PN Scripts Assistant: Setup", "PN Scripts Assistant: настройка"},
	"w.sub":        {"Let's get your machine ready. It takes a few minutes.", "Нека подготвим компютъра ви. Отнема няколко минути."},
	"w.checking":   {"checking your machine…", "проверявам компютъра ви…"},
	"w.lang.label": {"Language", "Език"},
	"w.lang.bg":    {"Bulgarian", "Български"},
	"w.lang.en":    {"English", "Английски"},
	"w.back":       {"Back", "Назад"},
	"w.next":       {"Next", "Напред"},
	"w.start":      {"Start the program", "Стартирай програмата"},
	"w.closing":    {"Something is still installing. Closing now stops it.", "Все още се инсталира нещо. Ако затворите сега, инсталирането спира."},

	// The line about this computer.
	"w.m.cores": {"{n} cores", "{n} ядра"},
	"w.m.ram":   {"{n}GB RAM", "{n} GB памет"},
	"w.m.gpu":   {"GPU: {name}", "Видеокарта: {name}"},
	"w.m.nogpu": {"no discrete GPU", "няма отделна видеокарта"},

	// The names of the steps, in the bar and on the stage.
	"step.welcome": {"Welcome", "Начало"},
	"step.brain":   {"How it thinks", "Как мисли"},
	"step.where":   {"Where it lives", "Къде се пази"},
	"step.needs":   {"What it needs", "Какво му е нужно"},
	"step.name":    {"Name", "Име"},
	"step.voice":   {"Voice", "Глас"},
	"step.privacy": {"What it asks you about", "За какво ви пита"},
	"step.leave":   {"What may leave", "Какво може да излиза"},
	"step.apply":   {"Ready", "Готово"},

	// Welcome.
	"w.welcome.h": {"A private assistant, on your own computer", "Личен асистент на вашия собствен компютър"},
	"w.welcome.p1": {
		"It listens, answers, remembers what you tell it, and reads the files you point it at. All of that happens here. Nothing you say leaves this machine unless you choose to use a paid service, and it goes on working with the network unplugged.",
		"Слуша, отговаря, помни каквото му кажете и чете файловете, които му посочите. Всичко това става тук. Нищо от казаното от вас не напуска този компютър, освен ако не изберете платена услуга, и асистентът продължава да работи и без връзка с интернет.",
	},
	"w.welcome.p2": {
		"Setting it up takes a few minutes and one large download. This will say what each piece is for, how big it is and where it goes, before it fetches anything.",
		"Настройката отнема няколко минути и едно голямо изтегляне. Преди да изтегли каквото и да е, съветникът казва за какво служи всяка част, колко е голяма и къде отива.",
	},
	"w.welcome.cost": {
		"On this machine that is about {size} to download. You can choose a smaller brain, or use a paid service and download almost nothing.",
		"На този компютър това са около {size} за изтегляне. Можете да изберете по-малък мозък или платена услуга и да не изтегляте почти нищо.",
	},

	// How it thinks.
	"w.brain.h": {"Choose a brain", "Изберете мозък"},
	"w.brain.note": {
		"It needs a language model to think with. Run one on this machine, or send your messages to a paid service. You can change this later, or have both.",
		"Нужен му е езиков модел, с който да мисли. Пуснете модел на този компютър или изпращайте съобщенията си до платена услуга. Можете да промените това по-късно или да имате и двете.",
	},
	"w.brain.local": {"Run one here", "Модел на този компютър"},
	"w.brain.local.why": {
		"Free and private. Nothing you say leaves this computer, and it keeps working with the network unplugged.",
		"Безплатно и поверително. Нищо от казаното от вас не напуска този компютър и асистентът работи и без връзка с интернет.",
	},
	"w.brain.local.slow": {
		"Free and private, but this machine has {n}GB of RAM: enough to work, slowly enough to be frustrating.",
		"Безплатно и поверително, но този компютър има {n} GB памет: достатъчно, за да работи, но дразнещо бавно.",
	},
	"w.brain.paid": {"Use a paid API", "Платена услуга (API)"},
	"w.brain.paid.why": {
		"Stronger answers and fast on any machine. It costs per use, and your messages go to whichever company you choose.",
		"По-силни отговори и бързина на всеки компютър. Плаща се според използването, а съобщенията ви отиват при компанията, която изберете.",
	},
	"w.tag.private":     {"private", "поверително"},
	"w.tag.recommended": {"recommended", "препоръчително"},
	"w.models.note": {
		"Install as many as you like. You choose which one answers later, and can add any of the others from inside the program.",
		"Инсталирайте колкото искате. Кой да отговаря избирате по-късно, а останалите можете да добавите от самата програма.",
	},
	"w.models.room":         {"They go to {where}", "Отиват в {where}"},
	"w.models.ollamaFolder": {"ollama's own folder", "папката на самата Ollama"},
	"w.models.freeThere":    {", {n}GB free there", ", там има {n} GB свободни"},
	"w.wants":               {"wants {n}GB", "иска {n} GB"},
	"w.answers":             {"answers", "отговаря"},
	"w.useThis":             {"use this", "избери"},
	"w.installed":           {"installed", "инсталирано"},
	"w.install":             {"Install", "Инсталирай"},
	"w.update":              {"Update", "Обнови"},
	"w.lib.show":            {"Show every model there is", "Покажи всички налични модели"},
	"w.lib.reading":         {"Reading ollama's library…", "Чета библиотеката на Ollama…"},
	"w.lib.h":               {"Every model there is", "Всички налични модели"},
	"w.lib.note": {
		"{n} to choose from, the ones this machine can run first. Anything here installs the same way.",
		"{n} за избор, първи са тези, които този компютър може да изпълнява. Всичко тук се инсталира по същия начин.",
	},
	"w.lib.search":  {"Search by name: llama, qwen, vision, code…", "Търсене по име: llama, qwen, vision, code…"},
	"w.lib.showing": {"Showing 60 of {n}. Search to narrow it.", "Показани са 60 от {n}. Потърсете, за да стесните списъка."},
	"w.lib.none":    {"Nothing matches that.", "Няма съвпадения."},
	"w.pulls":       {"{n} pulls", "{n} изтегляния"},

	// A paid service and its key.
	"w.key.stored":  {"The key is stored only on this computer.", "Ключът се пази само на този компютър."},
	"w.key.saved":   {"{name}: key saved", "{name}: ключът е запазен"},
	"w.key.another": {"You can add another company below. It keeps one key for each.", "По-долу можете да добавите още една компания. Пази се по един ключ за всяка."},
	"w.key.choose":  {"Choose which one answers in Settings, at any time.", "Коя да отговаря избирате в „Настройки“ по всяко време."},
	"w.key.yours":   {"your key", "вашият ключ"},
	"w.key.custom":  {"{note} Give its address above; most need no key.", "{note} Въведете адреса му по-горе. За повечето не е нужен ключ."},
	"w.key.get":     {"Get a key at {where}", "Вземете ключ от {where}"},
	"w.key.save":    {"Save key", "Запази ключа"},
	"w.key.service": {"The company that answers", "Компанията, която отговаря"},
	"w.key.address": {"The address of the server", "Адресът на сървъра"},
	"w.key.field":   {"The key", "Ключът"},

	// Where it lives.
	"w.where.h": {"Where to keep it", "Къде да се пази"},
	"w.where.p1": {
		"Everything the assistant learns (what you tell it, what it reads, every conversation) lives in one folder. Nothing else on your computer is touched, and deleting that folder removes the brain completely.",
		"Всичко, което асистентът научава (каквото му кажете, каквото прочете, всеки разговор), се пази в една папка. Нищо друго на компютъра ви не се пипа, а изтриването на тази папка премахва мозъка напълно.",
	},
	"w.where.p2": {
		"Choosing now is free. Moving it later copies the lot and deletes the original, which takes a while and is risky on a drive that might be unplugged.",
		"Сега изборът не струва нищо. По-късното преместване копира всичко и изтрива оригинала, което отнема време и е рисковано при диск, който може да бъде изваден.",
	},
	"w.drive.this":      {"This computer", "Този компютър"},
	"w.drive.removable": {" (removable)", " (преносим)"},
	"w.drive.free":      {"{free}GB free of {total}GB · {path}", "{free} GB свободни от {total} GB · {path}"},
	"w.folder.h":        {"Or somewhere else entirely", "Или на съвсем друго място"},
	"w.folder.note": {
		"Give a full path. It is checked before it is accepted, so a folder that cannot be written to is refused here rather than half way through installing.",
		"Въведете пълен път. Той се проверява, преди да бъде приет, така че папка, в която не може да се записва, се отказва тук, а не по средата на инсталирането.",
	},
	"w.folder.ph":    {"/path/to/a/folder", "/път/до/папка"},
	"w.folder.use":   {"Use this folder", "Използвай тази папка"},
	"w.folder.field": {"The full path of the folder", "Пълният път до папката"},

	// What it needs.
	"w.needs.h": {"What it needs", "Какво му е нужно"},
	"w.needs.p": {
		"These are the pieces the assistant runs on. Each one says what it is for, what stops working without it, and where it goes on this machine. Setup installs them for you, and nothing here needs a terminal.",
		"Това са частите, върху които работи асистентът. За всяка е казано за какво служи, какво спира да работи без нея и къде отива на този компютър. Съветникът ги инсталира вместо вас и нищо тук не изисква терминал.",
	},
	"w.req.local.h": {"For a brain on this machine", "За мозък на този компютър"},
	"w.req.local.note": {
		"You chose a paid service, so none of these are required: it can answer without them. Install them if you also want it to work offline and to remember things: the embedding model is what memory is made of.",
		"Избрахте платена услуга, затова нищо от това не е задължително: асистентът може да отговаря и без тях. Инсталирайте ги, ако искате да работи и без интернет и да помни: паметта се гради върху модела за векторно представяне.",
	},
	"w.req.need.h": {"Needed to run", "Нужно за работа"},
	"w.req.need.note": {
		"Without these it cannot answer at all. Install anything marked missing before going on.",
		"Без тях изобщо не може да отговаря. Преди да продължите, инсталирайте всичко, отбелязано като липсващо.",
	},
	"w.req.installNeeded": {"Install what's needed", "Инсталирай нужното"},
	"w.req.extras.h":      {"Add when you want them", "Добавете ги, когато поискате"},
	"w.req.extras.note": {
		"None of these are needed to start. Install any you want now, or add them later from inside the program, and you will not have to come back here.",
		"Нищо от това не е нужно, за да започнете. Инсталирайте сега каквото искате или го добавете по-късно от самата програма, без да се връщате тук.",
	},
	"w.req.installExtras": {"Install the extras", "Инсталирай допълненията"},
	"w.all.things":        {"{label} · {n} things", "{label} · {n} неща"},
	"w.all.about":         {", about {size}", ", около {size}"},
	"w.all.password":      {" · some need the administrator password", " · за някои е нужна администраторската парола"},
	"w.card.at":           {"Installed at {where}", "Инсталирано в {where}"},
	"w.card.will":         {"Will go to {where}", "Ще отиде в {where}"},
	"w.card.download":     {"{size} to download", "за изтегляне: {size}"},
	"w.card.free":         {"{n}GB free where it goes", "{n} GB свободни там, където отива"},
	"w.card.without":      {"Without this: {what}", "Без това: {what}"},
	"w.card.password": {
		"Optional. Installing it needs the administrator password, which your system asks for in its own window.",
		"По избор. За инсталирането е нужна администраторската парола, която системата ви иска в свой прозорец.",
	},
	"w.mark.ok":       {"installed", "инсталирано"},
	"w.mark.missing":  {"missing", "липсва"},
	"w.mark.optional": {"optional, not installed", "по избор, не е инсталирано"},

	// The name and the spoken language.
	"w.name.h": {"What to call it", "Как да се казва"},
	"w.name.p": {
		"It answers to its name, so this is both what it is called and the word that wakes it when you speak.",
		"Отзовава се на името си, така че това е и как се казва, и думата, която го събужда, когато говорите.",
	},
	"w.name.field": {"Its name", "Името му"},
	"w.save":       {"Save", "Запази"},
	"w.id.wake": {
		"Say this word and it starts listening. You can add other things it answers to later.",
		"Кажете тази дума и той започва да слуша. По-късно можете да добавите и други думи, на които се отзовава.",
	},
	"w.id.lang.h": {"The language you speak", "Езикът, на който говорите"},
	"w.id.lang.note": {
		"Told rather than guessed. Left to guess at a language it is unsure of, it translates instead of writing down what you said, so you get an answer in English about something you did not ask.",
		"По-добре казан, отколкото отгатнат. Когато трябва да отгатва език, в който не е сигурен, превежда, вместо да запише казаното от вас, и получавате отговор на английски за нещо, което не сте питали.",
	},

	// The voice.
	"w.voice.h": {"How it sounds", "Как звучи"},
	"w.voice.p": {
		"Pick the voice it answers in. You can listen to each one first, and change it later.",
		"Изберете гласа, с който отговаря. Можете първо да чуете всеки от тях и да го смените по-късно.",
	},
	"w.voice.h3": {"How it will sound", "Как ще звучи"},
	"w.voice.p2": {
		"Press Hear it to listen to each one, then pick the one you want. You can change this later in Settings.",
		"Натиснете „Чуй го“, за да чуете всеки глас, и после изберете този, който искате. Можете да го смените по-късно в „Настройки“.",
	},
	"w.voice.speaking": {"speaking…", "говори…"},
	"w.voice.hear":     {"▶ Hear it", "▶ Чуй го"},
	"w.voice.notYet":   {"not yet", "още не"},

	// How much it asks.
	"w.privacy.h": {"What it asks you about, and what may leave", "За какво ви пита и какво може да излиза"},
	"w.privacy.p": {
		"Two separate settings. The first is how much it stops to ask before doing something on this machine; it is the same setting as under Permissions. The second is what may leave this machine; it is the same setting as Privacy under System. Neither changes the other, and you can change both later.",
		"Две отделни настройки. Първата е колко често спира да пита, преди да направи нещо на този компютър. Това е същата настройка като в „Разрешения“. Втората е какво може да напуска този компютър. Това е същата настройка като „Поверителност“ в „Система“. Никоя не променя другата и можете да смените и двете по-късно.",
	},
	"w.privacy.more": {"Anything else it should ask about", "Нещо друго, за което да пита"},
	"w.privacy.ph":   {"/a/folder/ or a-file-name.txt", "/някаква/папка/ или име-на-файл.txt"},
	"w.files.free": {
		"Set to act freely, it is not stopped by these files either. Reading one is written down with the reason it would have asked, and nothing waits for you.",
		"Когато е настроен да действа свободно, не спира и пред тези файлове. Прочитането на такъв файл се записва заедно с причината, поради която би попитал, и нищо не чака вас.",
	},
	"w.files.ask": {
		"These are the files where it stops and puts the request to you first, whatever else you have allowed, and it remembers what you answer, so it asks once rather than every time.",
		"Това са файловете, пред които спира и първо пита вас, каквото и друго да сте позволили. Помни отговора ви, така че пита веднъж, а не всеки път.",
	},
	"w.always": {"always", "винаги"},
	"w.remove": {"remove", "премахни"},

	// What may leave.
	"w.leave.h": {"What may leave this machine", "Какво може да напуска този компютър"},
	"w.leave.p": {
		"One choice. The recommended one is first; you can change it later under System.",
		"Един избор. Препоръчителният е първи. Можете да го смените по-късно в „Система“.",
	},
	"w.leave.held": {
		"You saved a key for a paid service. It is not used while this is set to {mode}: only the model on this computer answers. Choose open to let the paid service answer, or keep it and install a model to run here.",
		"Запазили сте ключ за платена услуга. Той не се използва, докато тук е избрано „{mode}“: отговаря само моделът на този компютър. Изберете „отворено“, за да отговаря платената услуга, или оставете така и инсталирайте модел за този компютър.",
	},
	"w.mode.private":  {"private", "поверително"},
	"w.mode.research": {"research", "проучване"},
	"w.mode.open":     {"open", "отворено"},

	// Ready.
	"w.ready.h": {"Ready", "Готово"},
	"w.ready.p": {
		"This is what is on your machine now, and where each piece of it lives.",
		"Ето какво има сега на компютъра ви и къде се намира всяка част.",
	},
	"w.ov.learns":  {"Everything it learns", "Всичко, което научава"},
	"w.ov.default": {"the default folder", "папката по подразбиране"},
	"w.ov.not": {
		"Not installed: {names}. You can add any of them later from inside the program.",
		"Не е инсталирано: {names}. Можете да добавите всяко от тях по-късно от самата програма.",
	},
	"w.ticks.h":       {"Checked, not assumed", "Проверено, а не предположено"},
	"w.ticks.again":   {"Check again", "Провери отново"},
	"w.tick.yes":      {"yes", "да"},
	"w.tick.no":       {"no", "не"},
	"w.tick.checking": {"being checked", "проверява се"},
	"w.tick.skip":     {"left out", "пропуснато"},

	// What stops Next, and the line beside the buttons.
	"w.block.brain": {"Install a model to run here, or save a key for a paid API.", "Инсталирайте модел за този компютър или запазете ключ за платена услуга."},
	"w.block.needs": {"Still to install: {names}.", "Остава да се инсталира: {names}."},
	"w.st.working":  {"Working…", "Работя…"},
	"w.st.failed":   {"That did not finish. See the log above.", "Това не завърши. Вижте подробностите по-горе."},
	"w.st.ready":    {"Everything is ready.", "Всичко е готово."},
	"w.st.held": {
		"The paid service is not used while what may leave is not set to open. Choose open on the step before, or install a model to run here.",
		"Платената услуга не се използва, докато „Какво може да излиза“ не е на „отворено“. Изберете „отворено“ на предишната стъпка или инсталирайте модел за този компютър.",
	},
	"w.st.needed":   {"{n} requirement(s) still needed", "Остават нужни неща: {n}"},
	"w.st.starting": {"Starting your assistant…", "Стартирам асистента ви…"},

	// An install as it runs.
	"w.prog.stopped": {"Stopped part way", "Спря по средата"},
	"w.prog.done":    {"Done", "Готово"},
	"w.prog.working": {"Working…", "Работя…"},
	"w.prog.details": {"Show the technical details", "Покажи техническите подробности"},
	"w.prog.bar":     {"How far the install has come", "Докъде е стигнало инсталирането"},
}

/*
 * wizardSaid is what the program says to the page in English, and how the
 * page says it in Bulgarian. A value in braces is whatever stands there.
 */
var wizardSaid = [][2]string{
	// The model list of setup (preflight.ModelOptions): the label and the
	// one thing about each that would change somebody's mind.
	{"Smallest", "Най-малък"},
	{"Quickest", "Най-бърз"},
	{"Balanced", "Балансиран"},
	{"Newer", "По-нов"},
	{"General", "Общ"},
	{"Mistral", "Mistral"},
	{"Gemma", "Gemma"},
	{"Reasoning", "Разсъждаващ"},
	{"Largest", "Най-голям"},
	{"Suggested", "Предложен"},
	{"answers immediately, and is easily confused", "отговаря веднага и лесно се обърква"},
	{"the quickest to load and to start writing, and weaker in Bulgarian", "най-бързо се зарежда и започва да пише, но е по-слаб на български"},
	{"slower to load, and better in Bulgarian", "зарежда се по-бавно, но е по-добър на български"},
	{"asks for its tools in the proper form, and takes about 1 GB more memory", "иска инструментите си в правилната форма и заема около 1 GB повече памет"},
	{"the same size, tuned for conversation rather than code", "със същия размер, настроен за разговор, а не за код"},
	{"good at European languages", "добър с европейските езици"},
	{"Google's open model, strong at summarising", "отвореният модел на Google, силен в обобщаването"},
	{"works problems through step by step, and takes its time", "решава задачите стъпка по стъпка и не бърза"},
	{"the best answers this can run locally, if you have the memory", "най-добрите отговори, които може да даде на този компютър, ако паметта стига"},
	{"the only size that fits comfortably here", "единственият размер, който се побира удобно тук"},
	{"slow on CPU, but workable", "бавен на процесор, но използваем"},
	{"slower on a processor, and better in Bulgarian", "по-бавен на процесор, но по-добър на български"},
	{"fast on your GPU", "бърз на вашата видеокарта"},

	// Where a part is or goes (preflight, Location).
	{"{path}: system libraries, installed by apt", "{path}: системни библиотеки, инсталирани чрез apt"},
	{"{path}: system headers, installed by apt", "{path}: системни заглавни файлове, инсталирани чрез apt"},
	{"{path}, installed by apt", "{path}, инсталирано чрез apt"},
	{"{size}, plus a few minutes to build the recogniser", "{size} и няколко минути за компилиране на разпознавача"},

	// The paid services (llm.Services): what each is.
	{"Claude. Strong at long reasoning and at using tools.", "Claude. Силен в дългите разсъждения и в работата с инструменти."},
	{"GPT. The protocol every other company on this list copied.", "GPT. Протоколът, който всички останали компании в този списък са възприели."},
	{"One key, models from every major company behind it.", "Един ключ, а зад него са моделите на всички големи компании."},
	{"Gemini. Very large context and a free tier to try it on.", "Gemini. Много голям контекст и безплатен план, с който да го изпробвате."},
	{"Open models, answered faster than anything else here.", "Отворени модели, които отговарят по-бързо от всичко друго тук."},
	{"Strong at code and reasoning, and much cheaper than most.", "Силен в кода и разсъжденията и много по-евтин от повечето."},
	{"European, and open about what it trains on.", "Европейска компания, която открито казва с какво обучава моделите си."},
	{"Grok.", "Grok."},
	{"A wide catalogue of open models, hosted.", "Широк каталог от отворени модели, поддържани при доставчика."},
	{"Open models, tuned for speed.", "Отворени модели, настроени за бързина."},
	{"Open models on their own silicon. Very fast.", "Отворени модели върху собствени чипове. Много бързо."},
	{"Answers with the web searched and cited.", "Отговаря, като търси в интернет и посочва източниците."},
	{"Somewhere else", "Другаде"},
	{"the address of any OpenAI-compatible server", "адреса на всеки сървър, съвместим с OpenAI"},
	{"LM Studio, vLLM, llama.cpp, LocalAI, or another machine.", "LM Studio, vLLM, llama.cpp, LocalAI или друг компютър."},
	{"the {name} key starts with {prefix}", "ключът за {name} започва с {prefix}"},
	{"that is a {name} key; choose {name} above", "това е ключ за {name}. Изберете {name} по-горе"},

	// The protected places a person adds.
	{"Something you added", "Нещо, което вие добавихте"},

	// The voices (voice.go) and the spoken languages (identity.go).
	{"A robot", "Робот"},
	{"A man", "Мъж"},
	{"A woman", "Жена"},
	{"a machine, and clear about it", "машина, която не го крие"},
	{"a man's voice", "мъжки глас"},
	{"a woman's voice", "женски глас"},
	{"arrives with Voice (speaking)", "идва заедно с „Глас (говорене)“"},
	{"Let it guess", "Нека отгатне сам"},
	{"That voice could not speak.", "Този глас не можа да проговори."},
	{"That voice could not be chosen.", "Този глас не можа да бъде избран."},
	{"that voice is not installed yet", "този глас още не е инсталиран"},
	{"That could not be saved.", "Това не можа да се запази."},
	{"Saved.", "Запазено."},

	// What a refusal says (server.go, identity.go, chosenmodel.go, library.go).
	{"Give a folder.", "Посочете папка."},
	{"Give the full path, starting with /.", "Въведете пълния път, започващ с /."},
	{
		"Cannot write to {path}. Pick somewhere inside your own folders, or choose a drive above.",
		"Не може да се записва в {path}. Изберете място във вашите собствени папки или диск от списъка по-горе.",
	},
	{"I could not read that.", "Не успях да прочета това."},
	{"Which model?", "Кой модел?"},
	{"{name} is not installed.", "{name} не е инсталиран."},
	{"give it a name, or leave {name}", "дайте му име или оставете {name}"},
	{"that is a long name, keep it under 40 letters", "името е дълго, нека е под 40 знака"},
	{"I do not know that language", "Не познавам този език"},
	{"I do not know a service called {name}", "Не познавам услуга с име {name}"},
	{"that address needs to start with http:// or https://", "адресът трябва да започва с http:// или https://"},
	{"give the address of the server", "въведете адреса на сървъра"},
	{"no key given", "не е въведен ключ"},
	{"no folder was given", "не е посочена папка"},
	{"could not read {path}: {why}", "не успях да прочета {path}: {why}"},
	{"could not create the settings folder: {why}", "не успях да създам папката с настройките: {why}"},
	{"could not create {path}: {why}", "не успях да създам {path}: {why}"},
	{"{path} cannot be written to: {why}", "в {path} не може да се записва: {why}"},
	{"{level} is not a choice here: it is ask, granted, important or everything", "{level} не е избор тук: възможните са ask, granted, important и everything"},
	{"{mode} is not a choice here: it is private, research or open", "{mode} не е избор тук: възможните са private, research и open"},
	{"{language} is not a language of the wizard: it is bg or en", "{language} не е език на съветника: възможните са bg и en"},
	{"no job called {id}", "няма професия с име {id}"},
	{"I could not reach the library.", "Не успях да се свържа с библиотеката."},
	{
		"I could not reach ollama's library just now. The models above are installable without it.",
		"В момента не успях да се свържа с библиотеката на Ollama. Моделите по-горе могат да се инсталират и без нея.",
	},

	// The checks of the last step (ready.go, organisation.go).
	{"It can think", "Може да мисли"},
	{"It can remember what you tell it", "Може да помни каквото му кажете"},
	{"It has somewhere to keep what it learns", "Има къде да пази това, което научава"},
	{"It can speak", "Може да говори"},
	{"It can hear you", "Може да ви чува"},
	{"It will ask before reading your keys", "Ще пита, преди да чете ключовете ви"},
	{"You can start it again from the menu", "Можете да го стартирате отново от менюто"},
	{"It has people to do the work", "Има кой да върши работата"},
	{"Everyone can do their job on this machine", "Всеки може да върши работата си на този компютър"},
	{"waiting for the install to finish", "изчаква края на инсталирането"},
	{"that folder cannot be written to", "в тази папка не може да се записва"},
	{"no voice is installed", "няма инсталиран глас"},
	{"robot", "робот"},
	{"man", "мъж"},
	{"woman", "жена"},
	{"not while it is set to act freely, so reading them is recorded instead", "не и докато е настроен да действа свободно, затова четенето им само се записва"},
	{"{n} of {m} places", "{n} от {m} места"},
	{"every rule is switched off", "всички правила са изключени"},
	{"not added yet", "още не е добавено"},
	{"using a paid service", "с платена услуга"},
	{"no model is installed", "няма инсталиран модел"},
	{
		"the paid service is not used while what may leave is not set to open, and no model is installed here",
		"платената услуга не се използва, докато „Какво може да излиза“ не е на „отворено“, а тук няма инсталиран модел",
	},
	{"{model} answered in {n}s", "{model} отговори за {n} сек."},
	{"no embedding model, so it will answer but not remember", "няма модел за векторно представяне, затова ще отговаря, но няма да помни"},
	{"it will answer but not remember: {why}", "ще отговаря, но няма да помни: {why}"},
	{"Ollama is not running, and it is what runs a model on this machine", "Ollama не работи, а именно тя изпълнява модела на този компютър"},
	{"it did not answer in time, which on a processor can mean it is simply slow", "не отговори навреме, което на процесор може да значи, че просто е бавен"},
	{"that model is not installed", "този модел не е инсталиран"},
	{"nobody on the roster is working: every agent is suspended or retired", "никой от състава не работи: всички специалисти са спрени или освободени"},
	{"{who} sits in {seat}, which is not on the chart", "{who} е на място {seat}, което го няма в структурата"},
	{"the {seat} seat names a job it does not know, {job}", "мястото {seat} посочва професия, която не е позната: {job}"},
	{"{problem} (and {n} more, see Organisation)", "{problem} (и още {n}, вижте „Организация“)"},
	{
		"{working} working, {seats} seats of which {empty} empty · {jobs} jobs to hire from",
		"{working} работят, {seats} места, от които {empty} свободни · {jobs} професии за наемане",
	},
	{"{what} downloaded, read in when it opens", "{what}: изтеглено, ще се прочете при отваряне"},
	{"ESCO and O*NET", "ESCO и O*NET"},
	{"the web is closed while privacy is private", "интернет е затворен, докато поверителността е „поверително“"},
	{"Godot is not installed", "Godot не е инсталиран"},
	{"nothing here can make a picture", "тук няма с какво да се направи картина"},
	{"{who}: the web is closed while privacy is private", "{who}: интернет е затворен, докато поверителността е „поверително“"},
	{"{who}: Godot is not installed", "{who}: Godot не е инсталиран"},
	{"{who}: nothing here can make a picture", "{who}: тук няма с какво да се направи картина"},
	{
		"No speech recogniser or model is installed yet. Open Setup and let it install whisper and a speech model; it downloads both and needs nothing from you but a moment.",
		"Все още не е инсталиран разпознавач на реч или модел за реч. Отворете съветника за настройка и го оставете да инсталира whisper и модел за реч: той изтегля и двете и иска от вас само минутка.",
	},
	{
		"{command} is installed but its speech model is missing. Open Setup to download one, or fetch it by hand with: bash ./models/download-ggml-model.sh small",
		"{command} е инсталиран, но моделът му за реч липсва. Отворете съветника за настройка, за да изтеглите модел, или го изтеглете ръчно с: bash ./models/download-ggml-model.sh small",
	},

	// What an install is doing (readableStep), above its bar.
	{"Adding to the applications menu", "Добавяне в менюто с приложения"},
	{"Downloading the language model", "Изтегляне на езиковия модел"},
	{"Downloading {what}", "Изтегляне на {what}"},
	{"Installing {what}", "Инсталиране на {what}"},

	// The program's own lines in the install log, said under the bar while
	// it runs (setup/server.go and the installers of package preflight).
	{"This needs Ollama to run models. Fetching that first.", "За да работят модели, е нужна Ollama. Първо се изтегля тя."},
	{"Ollama could not be installed, so the model was not fetched.", "Ollama не можа да се инсталира, затова моделът не беше изтеглен."},
	{"Stopped at step {n} of {m}. Nothing after this was attempted.", "Спря на стъпка {n} от {m}. Нищо след нея не е опитвано."},
	{"All done.", "Всичко е готово."},
	{"Failed: {why}", "Не се получи: {why}"},
	{"Added to the applications menu: {entry}", "Добавено в менюто с приложения: {entry}"},
	{"Nothing here is called {name}.", "Тук няма нищо с име {name}."},
	{
		"Ollama {have} is already here ({where}), as new as the {want} this installs or newer, so it is used as it is.",
		"Ollama {have} вече е тук ({where}) и е не по-стара от версията {want}, която се инсталира, затова се използва както е.",
	},
	{"Unpacking.", "Разархивиране."},
	{"Installed {what}", "Инсталирано: {what}"},
	{"This computer's own services did not take it ({why}).", "Услугите на този компютър не я приеха ({why})."},
	{"Ollama is running, and will start with your session.", "Ollama работи и ще се стартира заедно със сесията ви."},
	{"Installed, but it could not be started: {why}", "Инсталирано е, но не можа да се стартира: {why}"},
	{
		"Ollama is running. Nothing on this computer starts it by itself, so the assistant starts it when it opens and stops it when it closes.",
		"Ollama работи. Нищо на този компютър не я стартира само, затова асистентът я стартира, когато се отвори, и я спира, когато се затвори.",
	},
	{"An Ollama already answers at {url}, so that one is used as it is.", "На {url} вече отговаря Ollama, затова се използва тя, както е."},
	{"The voice is installed.", "Гласът е инсталиран."},
	{
		"Fetching the new voices; the ones an older version installed are no longer used.",
		"Изтеглят се новите гласове. Тези, които е инсталирала по-стара версия, вече не се използват.",
	},
	{"Installing the build tools first.", "Първо се инсталират инструментите за компилиране."},
	{"Building it. This takes a few minutes.", "Компилира се. Това отнема няколко минути."},
	{
		"Downloading the speech model. It understands 99 languages, Bulgarian among them.",
		"Изтегля се моделът за реч. Той разбира 99 езика, сред които и български.",
	},
	{"Listening is installed.", "Слушането е инсталирано."},
	{"{name} is already here and is the published file", "{name} вече е тук и е публикуваният файл"},
	{
		"{name} is here but is not the published file; fetching the published one",
		"{name} е тук, но не е публикуваният файл. Изтегля се публикуваният",
	},
	{"Fetching whisper.cpp {tag}.", "Изтегля се whisper.cpp {tag}."},
	{"Moving whisper.cpp to the release {tag}.", "whisper.cpp се премества на версия {tag}."},
	{"Checked: whisper.cpp is the pinned commit {id}.", "Проверено: whisper.cpp е точно на закрепената версия {id}."},
	{"Fetching {name}", "Изтегля се {name}"},
	{
		"{link} is a link somebody else made, and is left alone; Godot {version} is at {where}",
		"{link} е връзка, направена от някой друг, и не се пипа. Godot {version} е в {where}",
	},
	{
		"{link} is a Godot this program did not install, and is left alone; Godot {version} is at {where}",
		"{link} е Godot, който тази програма не е инсталирала, и не се пипа. Godot {version} е в {where}",
	},
	{
		"Godot {version} is in use; the one before it is kept at {where}, and godot4 can be pointed back at it",
		"Използва се Godot {version}. Предишната версия се пази в {where} и godot4 може да бъде върнат към нея",
	},
	{"Godot {version} is installed at {where}", "Godot {version} е инсталиран в {where}"},
	{"ESCO {version}, {language}", "ESCO {version}, {language}"},
	{"O*NET {version}", "O*NET {version}"},
	{
		"Downloaded. The assistant reads them in the next time it opens, or when you open Organisation.",
		"Изтеглено. Асистентът ще ги прочете при следващото си отваряне или когато отворите „Организация“.",
	},
	{
		"Downloaded. The assistant reads it in the next time it opens, or when you open Organisation.",
		"Изтеглено. Асистентът ще го прочете при следващото си отваряне или когато отворите „Организация“.",
	},
	{
		"The downloaded files are gone. Jobs already read into a brain stay there.",
		"Изтеглените файлове са премахнати. Професиите, вече прочетени в някой мозък, остават там.",
	},
	{
		"Ollama is being installed again, so the assistant stopped its own until that is done.",
		"Ollama се инсталира отново, затова асистентът спря своята, докато това приключи.",
	},
	{"Ollama was started as your own service and does not answer yet.", "Ollama беше стартирана като ваша собствена услуга и още не отговаря."},
	{"Ollama could not be started: {why}", "Ollama не можа да се стартира: {why}"},
	{
		"Ollama was not running, so the assistant started its own ({binary}) and will stop it when it closes.",
		"Ollama не работеше, затова асистентът стартира своя ({binary}) и ще я спре, когато се затвори.",
	},
	{"Waiting for the running Ollama to let go of its files.", "Изчаква се работещата Ollama да освободи файловете си."},
	{"Downloaded {size}", "Изтеглено: {size}"},
	{"{done} of {total}", "{done} от {total}"},
	{"Unpacked {n} files into {where}", "Разархивирани са {n} файла в {where}"},
	{"Checked: the {algorithm} of {name} matches the release", "Проверено: {algorithm} на {name} съвпада с публикуваната версия"},
}

// Languages the wizard can be read in.
const (
	bulgarian = "bg"
	english   = "en"
)

// everySaid is every sentence the program says to the page, the shared ones
// included.
func everySaid() [][2]string {
	all := make([][2]string, 0, len(wizardSaid)+len(sharedWithTheMainPage))
	all = append(all, wizardSaid...)
	all = append(all, sharedWithTheMainPage...)

	return all
}

/*
 * pageStrings is the table as the page reads it: the named sentences, and
 * the said ones split into those that are whole and those with a value.
 *
 * Not escaped for HTML: the page is served as one document and the table
 * sits inside its script, where "&" must stay "&".
 */
func pageStrings() string {
	whole := map[string]string{}
	shaped := [][2]string{}

	for _, pair := range everySaid() {
		if strings.Contains(pair[0], "{") {
			shaped = append(shaped, pair)

			continue
		}

		whole[pair[0]] = pair[1]
	}

	// The most fixed words first, so "Downloading the language model" is
	// not taken for "Downloading {what}", and never by the order of a map.
	sort.SliceStable(shaped, func(i, j int) bool {
		return fixedLength(shaped[i][0]) > fixedLength(shaped[j][0])
	})

	var out bytes.Buffer

	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)

	_ = enc.Encode(map[string]any{"keys": wizardKeyed, "whole": whole, "shaped": shaped})

	return strings.TrimSpace(out.String())
}

var placeholder = regexp.MustCompile(`\{([a-z]+)\}`)

// fixedLength is how much of a sentence is words rather than values.
func fixedLength(sentence string) int {
	return len(placeholder.ReplaceAllString(sentence, ""))
}

// shapeOf is the pattern a sentence with values in it is known by, and the
// names of its values in the order they stand.
func shapeOf(sentence string) (*regexp.Regexp, []string) {
	var names []string

	var b strings.Builder

	b.WriteString(`(?s)^`)

	rest := sentence

	for {
		at := placeholder.FindStringSubmatchIndex(rest)
		if at == nil {
			b.WriteString(regexp.QuoteMeta(rest))

			break
		}

		b.WriteString(regexp.QuoteMeta(rest[:at[0]]))
		name := rest[at[2]:at[3]]

		// How much has arrived and of how much: an amount, never words.
		if name == "done" || name == "total" {
			b.WriteString(`([0-9][0-9.,]*\s?[KMGT]?i?B)`)
		} else {
			b.WriteString(`(.+?)`)
		}

		names = append(names, name)
		rest = rest[at[1]:]
	}

	b.WriteString(`$`)

	return regexp.MustCompile(b.String()), names
}

/*
 * inBulgarian says a sentence of the program's in Bulgarian, the way the
 * page does: whole when it is known whole, by its shape when it carries a
 * value, and a value that is itself a sentence is said in Bulgarian too.
 * The second answer is whether anything was known.
 *
 * The page has the same few lines in its own script; this one is what the
 * tests read the table with, and both are held to the same answers
 * (TestThePageAndTheProgramSayTheSameBulgarian).
 */
func inBulgarian(text string) (string, bool) {
	return sayIn(text, 0)
}

func sayIn(text string, depth int) (string, bool) {
	text = strings.TrimSpace(text)

	if text == "" || depth > 3 {
		return text, false
	}

	all := everySaid()

	for _, pair := range all {
		if pair[0] == text {
			return pair[1], true
		}
	}

	// Several things said in one line, each said on its own.
	for _, between := range []string{" · ", ", "} {
		parts := strings.Split(text, between)
		if len(parts) < 2 {
			continue
		}

		said := make([]string, 0, len(parts))
		every := true

		for _, part := range parts {
			inner, known := sayIn(part, depth+1)
			if !known {
				every = false

				break
			}

			said = append(said, inner)
		}

		if every {
			return strings.Join(said, between), true
		}
	}

	shaped := [][2]string{}

	for _, pair := range all {
		if strings.Contains(pair[0], "{") {
			shaped = append(shaped, pair)
		}
	}

	sort.SliceStable(shaped, func(i, j int) bool {
		return fixedLength(shaped[i][0]) > fixedLength(shaped[j][0])
	})

	for _, pair := range shaped {
		shape, names := shapeOf(pair[0])

		found := shape.FindStringSubmatch(text)
		if found == nil {
			continue
		}

		said := pair[1]

		for i, name := range names {
			value := found[i+1]

			if inner, known := sayIn(value, depth+1); known {
				value = inner
			}

			said = strings.ReplaceAll(said, "{"+name+"}", value)
		}

		return said, true
	}

	return text, false
}

/*
 * setupPage is the page as it is served: its source with the table of
 * sentences written into its script.
 */
var setupPage = strings.Replace(pageSource, "/*WIZARD-STRINGS*/null", pageStrings(), 1)
