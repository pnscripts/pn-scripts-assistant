# Changelog

What changed, in the terms somebody using it would notice. The full history is
in the commits; this is the part worth reading before updating.

Versions follow [semantic versioning](https://semver.org). From 1.0.0 on, the
first number changes only when something you rely on stops working the way it
did (a setting, a command, where the data lives); the second when something
new arrives; the third for fixes. Before 1.0.0 the second number changed
whenever something visible changed.

## Unreleased

- **The newest document is read first**, also one your office has just shared,
  and what is learned from your documents comes before what is learned from the
  program's own guides.
- **Documents shared by an office are read, shown and found.** They were kept
  out as part of the assistant's own protected folder: the Documents page did
  not list them and no question found them.
- **When your message names a document that has not been read, the assistant
  says so first.** Such a document is read at that moment. If it cannot be read
  yet, or holds no text that can be read, a line above the answer says that
  nothing below comes from it and that a price, a date or a name from it would
  be a guess. A job started with "as a task" says so as it starts and over its
  report. If an earlier version was read, the line says that the answer may be
  out of date. The answer is still the model's and may hold a guess; the known
  limits say when the line is there.
- **What an office takes back is forgotten at once**, also while the reading is
  paused: when you leave the office, or when a document leaves its library.
  Lines from it that waited for your yes go too. What you had agreed to comes
  back by itself if the document does, in the same office, and still says it;
  the lines that waited are asked again. Another office with a document of the
  same name starts with nothing decided. Your own copy of such a document, and
  what you said yourself, stay when you leave. Leaving a large office takes
  seconds.
- **A document that changed is learned from again.** It was read once and never
  after, so last year's price stayed believed and nobody was asked about the
  new one. Now what the document no longer says is not used, the new line is
  asked about, and a line you had agreed to or corrected gets a card: keep it
  all the same, or let it go. A line that another document says too stays,
  and so does one you also said in a conversation and agreed to, from this
  version on.
- **What you corrected, forgot or said no to stays so.** Another document with
  the old words, or the same one saved again, does not bring them back: at
  most you are asked. A line you only let go, because its document no longer
  said it, is asked about when the document says it again. When the document
  you corrected a line of is put right afterwards, nothing is asked. Another
  document that comes to say the corrected words is asked about, unless it is
  in your `knowledge` folder.
- **A line that two documents in your `knowledge` folder say stays when one of
  them drops it**, also in a memory begun before 1.6.0, where the second was
  taken for one you had said no to. It stays too when four or more documents
  say it. From the fourth on it was taken for a line of a form, and the fourth
  was not written down. What earlier versions did not write down is looked up
  once after the update; the known limits say how.
- **Your yes to a new price is kept.** Two sentences that differ only in a
  number were taken for the same one (at times also in a name or a "not"), and
  the second was answered "already knew that" and lost.
- **What is read while the model for the memory does not answer is learned when
  it is back**, also after a power cut. Before, the document counted as read
  and its lines were lost.
- **Text files in UTF-16 are read**, as Notepad and Excel can save them. One
  that an earlier version took for empty is read once it is saved again.
- **A message is not sent twice by two approvals.** If the mail server never
  confirmed it, a yes given before that sends nothing more. The office's log
  and *My requests* say "not confirmed" and not "failed", and that your Sent
  folder is the place to look first.
- **A correction of what is known about a file stays when the file is saved
  again.** The line about a file ends with the day it was last changed, and a
  new day brought the old line back.
- **Links in the assistant's own document folders are read only inside them.** A
  link in the `knowledge` folder or among the office's documents that leads
  somewhere else is no longer read. To learn from a folder elsewhere, add it
  under Places.
- **Pausing the reading stops it after the current document**, and only ordinary
  files are read: a pipe or a share that does not answer holds up nothing else.
- **The model is shown the part of a document you asked about**, not the
  heading that repeats the document's name.
- **Send on the Mail page asks your office first**, when the office wants
  sending approved by somebody else. The message waits, is sent once after the
  yes, and is not sent after a refusal or when the request runs out. If you
  change the message while it waits, an approval of the old text sends nothing:
  press Send again to ask about the new text.
- **A request to approve a file is said in Bulgarian on a Bulgarian page**
  ("Create" and "bytes" stood in English).

### На български

- **Най-новият документ се чете пръв**, и когато току-що е споделен от офиса,
  а наученото от вашите документи е преди наученото от собствените ръководства
  на програмата.
- **Документите, споделени от офиса, се четат, показват и намират.** Досега
  оставаха встрани като част от защитената папка на асистента: страницата
  „Документи“ не ги показваше и нито един въпрос не ги намираше.
- **Когато съобщението ви назовава непрочетен документ, асистентът първо казва
  това.** Такъв документ се чете в същия момент. Ако още не може да бъде
  прочетен или в него няма текст, който може да се прочете, ред над отговора
  казва, че нищо по-долу не идва от него и че цена, дата или име от него би
  било предположение. Задача, започната с „като задача“, го казва в началото
  и над отчета си. Ако е прочетен по-ранен вид на документа, редът казва, че
  отговорът може да не е актуален. Отговорът пак е на модела и в него може да има
  предположение; известните ограничения казват кога този ред се появява.
- **Това, което офисът си взема обратно, се забравя веднага**, и когато
  четенето е на пауза: когато напуснете офиса или когато документ излезе от
  библиотеката му. Редовете от него, които чакаха вашето „да“, също отпадат.
  Това, с което сте се съгласили, се връща, само ако документът се върне в
  същия офис и още го казва; редовете, които чакаха, се питат отново. В друг
  офис с документ със същото име нищо не е решено предварително. Вашето
  собствено копие на такъв документ и казаното от вас остават, когато
  напуснете. Напускането на голям офис отнема секунди.
- **От променен документ се учи отново.** Досега се четеше веднъж и никога
  повече, затова миналогодишната цена оставаше вярна и никой не ви питаше за
  новата. Сега това, което документът вече не казва, не се ползва, за новия ред
  ви питаме, а ред, с който сте се съгласили или който сте поправили, получава
  карта: да остане ли въпреки това, или да отпадне. Ред, който казва и друг
  документ, остава. Остава и ред, който сте казали и в разговор и сте приели,
  от тази версия нататък.
- **Това, което сте поправили, забравили или отказали, остава така.** Друг
  документ със старите думи или същият, записан отново, не ги връща: най-много
  ви питаме. За ред, който само сте оставили да отпадне, защото документът вече
  не го казваше, ви питаме, когато документът го каже отново. Когато документът,
  чийто ред сте поправили, бъде оправен след това, не ви питаме нищо. За друг
  документ, който започне да казва поправените думи, ви питаме, освен ако е в
  папката `knowledge`.
- **Ред, който казват два документа в папката `knowledge`, остава, когато
  единият вече не го казва**, също и в памет, започната преди 1.6.0, където
  вторият се смяташе за отказан от вас. Остава и когато го казват четири или
  повече документа. От четвъртия нататък редът се смяташе за част от формуляр
  и четвъртият не се записваше. Което по-ранните версии не са записали, се
  проверява веднъж след обновяването; известните ограничения казват как.
- **Вашето „да“ за нова цена се запазва.** Две изречения, които се различават
  само по число (понякога и по име или „не“), се смятаха за едно и също: за
  второто получавахте отговор, че вече се знае, и то се губеше.
- **Прочетеното, докато моделът за паметта не отговаря, се научава, когато той
  се върне**, също и след спиране на тока. Досега документът се броеше за
  прочетен, а редовете му се губеха.
- **Текстови файлове в UTF-16 се четат**, както ги записват понякога Notepad и
  Excel. Файл, който по-ранна версия е сметнала за празен, се прочита, когато
  бъде записан отново.
- **Едно съобщение не се изпраща два пъти заради две одобрения.** Ако пощенският
  сървър не го е потвърдил, „да“, дадено преди това, не изпраща нищо повече.
  Журналът на офиса и „Моите искания“ казват „без потвърждение“, а не
  „неуспешно“, и че първо трябва да погледнете в папката с изпратени.
- **Поправката ви на това, което се знае за един файл, остава, когато файлът
  бъде записан отново.** Редът за файла завършва с деня на последната промяна
  и нов ден връщаше стария ред.
- **Връзките в собствените папки за документи на асистента се четат само
  вътре в тях.** Връзка в папката `knowledge` или сред документите на офиса,
  която води другаде, вече не се чете. За да учи от папка на друго място,
  добавете я в „Места“.
- **Паузата спира четенето след текущия документ** и се четат само обикновени
  файлове: канал (pipe) или споделена папка, която не отговаря, не бави нищо
  друго.
- **Моделът вижда частта от документа, за която питате**, а не заглавието,
  което повтаря името му.
- **„Изпрати“ на страницата „Поща“ първо пита офиса**, когато той иска
  изпращането да се одобри от друг. Съобщението чака, изпраща се веднъж след
  „да“ и не се изпраща след отказ или когато заявката изтече. Ако промените
  съобщението, докато чака, одобрението на стария текст не изпраща нищо:
  натиснете „Изпрати“ отново, за да попитате за новия.
- **Заявката за одобрение на файл е на български на българска страница**
  („Create“ и „bytes“ бяха на английски).

## 2.0.9 (2026-12-28)

Faults we found while filming the program with a small model on an ordinary
computer.

- **You are told what was not done.** Asked to send an email, a small model
  could answer that it was "sent" although the step had failed. The program
  keeps its own record of each thing it tries, and when one of them did not
  succeed it now writes above the answer what was done and what was not:
  "Sent: Mira. Not sent: Bob (the mail server did not answer)." This covers
  email, drafts, the calendar, reminders and files, in conversations, on the
  phone and in automatic tasks. If an answer says that something was sent,
  deleted, paid or saved and nothing of the kind was tried, one plain line
  says so. That line goes by the words of the answer, and a rarer wording can
  pass it by.
- **A command that failed is no longer shown as done.** That holds after your
  yes too, on every page and on the phone. A command that only asked something
  may answer with a code: that is its answer, and no failure is shown.
- **An email the mail server never confirmed is marked "not confirmed".** The
  Mail page says to look in your Sent folder first, and *Send* asks once more
  before the same message goes a second time. It stays so until it is sent, or
  until you press *It did not arrive*.
- **If the model stops halfway, you still see what was already done.** Before,
  you got only the error.
- **A new email no longer depends on your incoming mail.** The model could
  name a message that nobody had read, and the draft was lost when the mail
  server did not answer. Now the draft is kept. If you asked for a reply and
  the message was not found, the draft says that it is not tied to any
  message. A reply goes only to a message the program really opened or listed
  in this conversation, and that is checked again after your yes.
- **Documents open however the model writes their name**: in brackets or
  quotes, by the number of a source in the conversation, or by file name
  alone. If the model names nothing, your documents are searched with your
  own question. A Word file or a PDF is read as text, and a small file that
  unpacks to an enormous one no longer fills the memory.
- **A document read only in part says so.** That holds for very long and
  damaged files: in the answer, in the search and in the list of documents.
  Tables of up to 250,000 rows can now be added up; a longer or a damaged one
  is refused, so you never get a total that leaves rows out.
- **A step that failed is not shown in red when a later step did the same
  thing.** The line stays, and says so.
- **Your own documents come first.** After *Add a folder* the page could say
  "No documents yet" for many minutes while the program read its own guides.
  Now your documents are read at once, and until then the page says how many
  are waiting.
- **A step that failed is no longer something to remember.** An error could
  come back as a proposed memory about you.

### На български

- **Казва ви се какво не е направено.** Помолен да изпрати имейл, малък модел
  можеше да отговори, че е „изпратен“, макар стъпката да не беше успяла.
  Програмата води свой запис за всяко нещо, което опитва, и когато нещо не е
  успяло, вече пише над отговора кое е направено и кое не: „Изпратено: Мира.
  Не е изпратено: Боб (пощенският сървър не отговори).“ Това важи за имейли,
  чернови, календара, напомнянията и файловете: в разговорите, на телефона и в
  автоматичните задачи. Ако отговорът твърди, че нещо е изпратено, изтрито,
  платено или записано във файл, а такова нещо не е опитвано, един спокоен ред
  го казва. Той се води по думите в отговора и по-рядка формулировка може да
  му убегне.
- **Неуспешната команда вече не се показва като изпълнена.** Това важи и след
  вашето „да“, на всяка страница и на телефона. Команда, която само пита нещо,
  може да отговори с код: това е отговорът ѝ и не се показва като неуспех.
- **Писмо, което пощенският сървър не е потвърдил, е отбелязано „без
  потвърждение“.** Страницата „Поща“ ви казва първо да погледнете в папката с
  изпратени, а „Изпрати“ пита още веднъж, преди същото писмо да тръгне втори
  път. Така остава, докато бъде изпратено или натиснете „Не е пристигнало“.
- **Ако моделът спре по средата, пак виждате какво вече е направено.** Досега
  получавахте само грешката.
- **Новият имейл вече не зависи от входящата ви поща.** Моделът можеше да
  посочи писмо, което никой не е чел, и черновата се губеше, ако пощенският
  сървър не отговори. Сега черновата се запазва. Ако сте поискали отговор, а
  писмото не е намерено, в черновата пише, че не е свързана с никое писмо.
  Отговаря се само на писмо, което програмата наистина е отворила или показала
  в списък в този разговор, и това се проверява отново след вашето „да“.
- **Документите се отварят, както и да е написал името им моделът**: в скоби
  или кавички, по номера на източник от разговора или само по името на файла.
  Ако моделът не посочи нищо, документите ви се претърсват с вашия въпрос.
  Файл на Word или PDF се чете като текст, а малък файл, който се разопакова
  до огромен, вече не запълва паметта.
- **Документ, прочетен само отчасти, си го казва.** Това важи за много дълги и
  за повредени файлове: в отговора, в търсенето и в списъка с документи.
  Вече може да се сумират таблици до 250 000 реда; по-дълга или
  повредена се отказва, за да не получите сбор, в който липсват редове.
- **Неуспешната стъпка не стои в червено, когато по-късна стъпка е свършила
  същото.** Редът остава и го казва.
- **Вашите документи са първи.** След „Добави папка“ страницата можеше
  дълго да показва „Още няма документи“, докато програмата четеше собствените
  си ръководства. Сега вашите документи се четат веднага, а дотогава
  страницата казва колко чакат.
- **Неуспешната стъпка вече не е нещо за помнене.** Грешка можеше да се върне
  като предложен спомен за вас.

## 2.0.8 (2026-12-27)

Faults we found ourselves, most of them while taking the pictures for the
Store.

- **The folder chosen in setup is the one that is used.** *Details* accepted a
  folder for the brain and everything stayed where it was. Now what setup has
  made moves there when it ends, a folder that already has a brain is opened
  with its own settings, and a folder that cannot be used is refused as you
  choose it, with the reason.
- **Moving the brain is safe through links.** If the brain's folder was a link
  to another disk, or the new folder was inside the brain under another name,
  `pn-scripts-assistant move` could remove the only copy. Such a move now
  carries the real folder, or is refused before anything is touched, and
  so is one that would write over a file that is already there. A move that
  fails takes its copies back.
- **An approved action is not also "waiting for you" in _What I did_.** One
  thing you were asked about was written there twice: as waiting and as done.
  Now it is one line, which says what became of it.
- **With the interface in Bulgarian, what it learned from files and sites is
  said in Bulgarian**: in *Memory*, under an answer and on the map. Your own
  words and the words of your documents stay as they were written.
- **Questions about a contract get the clause and not its heading.** The model
  was shown one sentence of the matching place, often the title over it, or
  "1." where the name of a party stood. Of 28 questions about deadlines, sums
  and parties, the answer was in front of the model for 15; now for all 28.
  What a small model then makes of it is another matter, and is written in the
  known limits.
- **When a small model writes only a broken tool call, it is not shown as the
  answer.**
  You saw a line of brackets and quotes; now it says that there is no answer
  and that asking again usually helps.
- **A local model that does not stop is stopped.** A small one can repeat
  itself without end; one wrote for almost two hours. Its answer now has a
  limit, and one that reaches it says that it was cut off there.

### На български

- **Папката, избрана при първото пускане, се ползва.** „Подробности“ приемаше
  папка за мозъка, а всичко оставаше на старото място. Сега направеното от
  настройката се премества там, щом тя приключи; папка, в която вече има
  мозък, се отваря със собствените си настройки, а папка, която не може да се
  ползва, се отказва още при избора, с причината.
- **Преместването на мозъка е безопасно и през връзки.** Ако папката на мозъка
  беше връзка към друг диск или новата папка беше вътре в него под друго име,
  `pn-scripts-assistant move` можеше да изтрие единственото копие. Сега се
  премества истинската папка или преместването се отказва, преди да е пипнато
  нещо; отказва се и такова, което би презаписало вече съществуващ файл. При
  неуспешно преместване копията се прибират.
- **Одобрено действие вече не стои в „Какво направих“ и като чакащо.** Едно и
  също нещо беше записано два пъти: като чакащо и като направено. Сега е един
  ред, който казва какво е станало.
- **При интерфейс на български наученото от файлове и сайтове е на
  български**: в „Памет“, под отговора и на картата. Вашите думи и думите от
  документите ви остават така, както са написани.
- **При въпрос за договор моделът получава самата клауза, а не заглавието
  ѝ.** Досега виждаше едно изречение от намереното място, често заглавието
  над него или само „1.“ вместо името на страната. От 28 въпроса за срокове,
  суми и страни отговорът беше пред модела при 15, а сега е при всички 28.
  Какво прави с него един малък модел е друг въпрос и е описано в известните
  ограничения.
- **Когато малък модел напише само грешно записано действие, то не се показва
  като отговор.** Виждаше се ред от скоби и кавички; сега пише, че няма отговор и
  че обикновено помага да попитате пак.
- **Локален модел, който не спира, се спира.** Малък модел може да се повтаря
  без край; един писа почти два часа. Сега отговорът му има граница, а ако
  я стигне, под него пише, че е прекъснат там.

## 2.0.7 (2026-12-27)

Ready for the Microsoft Store, and a way to report a bad answer.

- **_Report_ under an answer.** Answers are written by a language model, and
  one can be wrong in a way that matters: offensive, or dangerous to follow.
  *Report* opens a message to us in your own mail program with the answer in
  it (only the beginning of a long one). Nothing is sent until you send it, and you can delete from it what you
  do not want us to read. On a phone it says where to write.
- **A copy from the Microsoft Store leaves its updates to the Store.** It does
  not ask GitHub about new versions and offers no download from there. The
  program is not in the Store yet; this is what it needs to be.
- **Such a copy keeps what it knows where removal leaves it.** Windows deletes
  a removed Store program's folder under `AppData`, so the settings and the
  key of the brain are kept in your user folder there, beside the brain.
  *What it runs on* names the place, and a brain or a copy of it cannot be put
  under `AppData`. A brain from the ordinary Windows copy is found and opened.
- **The Windows program says in its file that it draws for the scale of each
  screen** and that it needs no administrator. Until now it told Windows the
  first only when its window opened.

### На български

- **„Подай сигнал“ под отговора.** Отговорите ги пише езиков модел и някой може
  да е сбъркан по начин, който има значение: обиден или опасен, ако го
  последвате. „Подай сигнал“ отваря писмо до нас във вашата програма за поща с
  отговора в него (при дълъг отговор само с началото му). Нищо не се изпраща, преди да го изпратите вие, и можете да
  изтриете това, което не искате да четем. На телефон пише къде да се обърнете.
- **Копие от Microsoft Store се обновява от Store.** То не пита GitHub за нови
  версии и не предлага изтегляне оттам. Програмата още не е в Store; това е
  нужното, за да бъде.
- **Такова копие пази каквото знае там, където остава след премахване.**
  Windows изтрива папката на премахната програма от Store в `AppData`, затова
  настройките и ключът на мозъка се пазят в потребителската ви папка, до
  мозъка. Страницата „На какво работи“ назовава мястото, а мозък или негово
  копие не може да се сложи в `AppData`. Мозък от обикновеното копие за Windows
  се намира и се отваря.
- **Програмата за Windows казва още във файла си, че рисува според мащаба на
  всеки екран** и че не ѝ трябва администратор. Досега съобщаваше първото на
  Windows чак когато прозорецът ѝ се отвори.

## 2.0.6 (2026-12-26)

Nothing is downloaded before you accept the terms and press the button.

- **Setup no longer begins the download by itself.** From 1.6.0 to 2.0.5 its
  first screen started downloading Ollama and two models (up to about 7.5 GB)
  as soon as it opened: before the terms were accepted, without naming the size
  and without asking. The guide said it only offered to. That was wrong, on
  every system, and it is put right here.
- **The terms come first**, in setup itself, and until they are accepted setup
  does nothing. Their text has not changed.
- **One button, and its price.** The first screen names each part, its size,
  all of it together, the free space it needs and the space that is free.
  *Download and continue* is the one press. With too little space it says so
  instead of starting.
- **_Continue without downloading_** opens the assistant without a model. It
  says over the conversation what does not work until then, and keeps the same
  button there and in *Settings*. After the download it answers at once,
  without a restart.
- **A start of the program downloads no model by itself.** Until 2.0.5 each
  start downloaded the model that answers and the one for memory when they were
  missing. Now only a download you started with that button and that was cut
  short goes on; one you paused, stopped or put away does not.
- **A project downloads only the model you approved with it.** One found
  missing later, when a service gave out half way, was downloaded without a
  word before it. Now the work stops and says what it needs. Goal mode, which
  you switch on yourself, stays as its notice says.
- **Closing setup stops its download at once** and removes what it installed,
  the unfinished part of a model too. Until 2.0.5 it went on for up to a minute
  behind the closed window and could leave Ollama and its archive behind.
  (Ollama installed as a service of the system keeps such a part itself, and it
  stays too when Ollama is on another computer or the assistant is running
  beside setup. Packages of the system, installed with the administrator's
  password, stay as well.) A computer that shuts down meanwhile is usually not
  a closed window: the download goes on at the next start (a model whose part is more
  than an hour old may begin again: Ollama clears such parts away).
- **Closing setup takes back only what it put there**: a part cut short half
  way too, and never a voice, a recogniser or a Godot that was there before it
  and that it only brought up to date. Until 2.0.5 it could remove those.
- **Removing Godot leaves your saved games.** Until 2.0.5 *Remove* in
  *Settings* also deleted the folder in which Godot keeps what was saved while
  playing the games made with it, although it said that they were untouched. A
  Godot that you put there yourself, its sources and the export templates of
  other releases stay too. So do a piper or a whisper.cpp of your own when the
  voice or the recogniser is removed, and installing those no longer puts a
  link in place of your own command.
- **Another program on this computer cannot start a model's download** in the
  assistant, install a part or software, or start a project: like the other
  decisions, these are taken in its window or on a device you paired with every
  right.
- **Ollama is put in place on Linux only once it is unpacked whole.** Closed in
  the middle of it, the program could leave an Ollama without its libraries
  that then counted as installed.
- **Setup asks the Ollama that your settings file names** (`OLLAMA_BASE_URL`).
  With one on another computer, setup opened again and offered to download what
  was there already. When Ollama does not answer, setup says that instead of
  calling its models missing.
- **Asking Go its version no longer makes Go download another one**, which it
  did when the assistant was started in the folder of a project that names a
  newer Go.

An assistant that is already set up needs nothing: its models stay.

### На български

- **Настройката вече не започва изтеглянето сама.** От 1.6.0 до 2.0.5 първият ѝ
  екран започваше да изтегля Ollama и два модела (до около 7,5 GB) веднага щом
  се отвори: преди приемането на условията, без да назове размера и без да
  попита. В ръководството пишеше, че само предлага. Това беше грешно на всички
  системи и тук е поправено.
- **Условията са първи**, в самата настройка, и докато не бъдат приети, тя не
  прави нищо. Текстът им не е променен.
- **Един бутон с цената му.** Първият екран назовава всяка част, размера ѝ,
  всичко заедно, нужното и наличното свободно място. „Изтегли и продължи“ е
  единственото натискане. При недостатъчно място екранът казва това, вместо да
  започне.
- **„Продължи без изтегляне“** отваря асистента без модел. Над разговора пише
  какво не работи дотогава, а същият бутон остава там и в „Настройки“. След
  изтеглянето асистентът отговаря веднага, без рестартиране.
- **Стартирането на програмата не изтегля модел само.** До 2.0.5 всяко
  стартиране изтегляше модела, който отговаря, и модела за паметта, ако
  липсват. Вече продължава само изтегляне, което сте започнали с този бутон и е
  било прекъснато; спряното или скритото от вас не продължава.
- **Проект изтегля само модела, който сте одобрили с него.** Модел, който се
  окажеше нужен по-късно, се изтегляше без предупреждение. Вече работата спира
  и казва какво ѝ трябва. Режимът за цели, който включвате вие, остава така,
  както пише в съобщението му.
- **Затварянето на настройката спира изтеглянето ѝ веднага** и премахва
  инсталираното от нея, както и недовършената част от модел. До 2.0.5 то
  продължаваше до минута зад затворения прозорец и можеше да остави Ollama и
  архива ѝ. (Ollama, инсталирана като услуга на системата, пази такава част
  сама. Тя остава и когато Ollama е на друг компютър или асистентът работи
  успоредно с настройката. Остават и
  пакетите на системата, инсталирани с паролата на администратора.)
  Изключването на компютъра междувременно обикновено не е отказ: изтеглянето продължава
  при следващото стартиране (модел, чиято част е отпреди повече от час, може да
  започне отначало: Ollama изчиства такива части).
- **Затварянето на настройката връща само това, което тя е сложила**: и част,
  прекъсната по средата, но никога глас, разпознаване на реч или Godot, които са
  били там преди нея и които тя само е обновила. До 2.0.5 можеше да премахне и
  тях.
- **Премахването на Godot оставя запазените ви игри.** До 2.0.5 „Премахни“ в
  настройките изтриваше и папката, в която Godot пази записаното при играене на
  направените с него игри, макар да пишеше, че те не са засегнати. Остават и
  Godot, който сами сте сложили, изходният му код и шаблоните за износ на други
  издания, а при премахване на гласа или на разпознаването на реч и вашите
  собствени piper и whisper.cpp. Инсталирането им вече не слага връзка на
  мястото на ваша команда.
- **Друга програма на този компютър не може да започне изтегляне на модел** в
  асистента, да инсталира част или софтуер и да стартира проект: както и другите
  решения, тези се вземат в прозореца му или от устройство, което сте свързали с
  всички права.
- **На Linux Ollama отива на мястото си едва когато е разопакована докрай.**
  Затворена по средата, програмата можеше да остави Ollama без библиотеките ѝ,
  която после се броеше за инсталирана.
- **Настройката пита онази Ollama, която е посочена във файла с настройките**
  (`OLLAMA_BASE_URL`). Ако тя е на друг компютър, настройката се отваряше
  отново и предлагаше да изтегли каквото вече го има. Когато Ollama не
  отговаря, екранът казва това, вместо да обяви моделите ѝ за липсващи.
- **Въпросът към Go за версията му вече не го кара да изтегля друга**, което
  ставаше, ако асистентът е стартиран в папката на проект, който посочва
  по-нова.

Асистент, който вече е настроен, не се нуждае от нищо: моделите му остават.

## 2.0.5 (2026-12-26)

Fewer needless questions while a goal works on Windows, more ways out of its
folder seen there, links and junctions judged by where they lead, and no file
lost when the brain links to its own old place.

- **What `fd` and `forfiles` run is recognised**, as what `find -exec` runs
  already was: `fd -x rm`, `fd -X rm`, `forfiles /c "cmd /c del @file"`. In a
  goal such a deletion is asked about when it leads out of the goal's folder.
- **The switches of `rd` and `del` in `cmd` are no paths.** `rd /s /q build` in
  the goal's own folder is no reason to ask. Only `cmd`'s own switches are read
  so, and only in a line that is known to stay in the goal's folder; `/other` is
  still a path.
- **More ways out of the goal's folder are seen on Windows**: `cd..`, `cd\`,
  `cd/d`, a drive (`D:`), `start /d` and `-WorkingDirectory`. A folder that cannot
  be read is asked about.
- **A junction in the project's folder that leads out of it is not part of it.**
  On Windows it was taken for a folder of the project's own, so a goal deleted
  and wrote through it without a question. A file written through one, a folder
  given to a coding agent and the folder of an office are judged the same way.
- **A file in the brain is not lost when the brain links to its own old place.**
  When the brain links to a file or folder there, everything in the old place
  stays where it is. Without such a link, what was written there while the brain
  was away is taken in as before.
- **`godot_build` exports into a short path of a project in a protected place**
  after your yes to the project. It was refused every time.
- **Subtitles with a second name on the disk (a hard link) are not written over**
  in a folder that takes no new files: the other name would change too.
- **In a goal on Windows a path from the root of the drive is asked about**
  (`del \other\x`). It was counted from the goal's folder.
- **An install that `find -exec` or `fd -x` runs is recognised as one.**
- **More that `xargs` is handed is read in a goal**: a file named among letters
  (`xargs -ra list`) or to a filter on the way (`ls | sort list | xargs rm`),
  `ls --recursive`, and the folder above, which `ls -a` lists.
- **In `cmd` a deletion written without a space is also seen** behind `if`, `for`,
  `call`, `start` and `>nul` (`if exist x rd\y`).
- **A folder and a short path in it are one question.** A call with a project and
  `.env` was asked about twice, and a build into such a place was refused after
  the first yes. Your yes is remembered for that place only, not for every
  `.env`.
- **A yes that does not hold says why**: the link leads elsewhere now, or the
  question was from before an update and did not name the place. A name that only
  begins like the one on the question is not taken for it.
- **The place a call writes to is asked about first**, before what its text only
  mentions, and one yes is for both. A card with more than six protected places
  says how many more there are. With a long reason the end of the path stands
  before it, so that a phone's notice shows it too. A script in one line that
  begins with `/` is not repeated on the card.
- **A link above a protected place is no longer asked about every time**: a rule
  of your own for the real folder, or the assistant's own folder, reached through
  a home folder that is a link. Your yes is remembered for the real place.
- **A Godot export into a short path goes into the project**, not into the folder
  the assistant was started from.
- **Subtitles can be made again in a folder nothing can be added to**, when the
  `.srt` itself may be changed. A hidden `.pn-subtitles-` folder left behind when
  the assistant was ended in the middle is removed the next time subtitles are
  made there.
- **When a program is missing, the message names it.**

## 2.0.4 (2026-12-25)

More commands that delete, install or commit are recognised, a goal is not
stopped any more by a space in the name of its folder, and every question about
a protected place says which place and why.

- **A deletion inside a goal's folder no longer asks because the folder has a
  space in its name.** This is so when the command gives the full path in quotes
  (`rm "/home/you/My project/x"`, `find "/home/you/My project" -delete`). One
  that is seen to lead out of the folder, or that may, still asks. So does a
  path that also holds a sign or a word of a command (`rm "/home/you/My
  project/how to find x.txt"`), and a line in which the name is split at its
  space again: `find "/home/you/My project" -exec sh -c "rm {}" \;`, or `find
  "/home/you/My project" | xargs rm` without `-print0` and `-0`.
- **More commands are recognised as deleting, installing or committing.**
  - On Windows a program named by a path with a space in it, as a word of its
    own behind `cmd /c`, and a shell named by such a path in quotes
    (`"C:\Program Files\Git\bin\bash.exe" -c "rm -rf x"`).
  - `git stash drop` and the other git commands that throw work away, whatever
    options stand before them (`git -C x stash drop`, `git --git-dir x clean
    -fd`). In a goal the folder in `--work-tree=` and `--git-dir=` counts too.
  - A command with more than twelve others in front of it (`nice`, `env`,
    `timeout`). One with more than fifty is asked about unread.
  - A command behind a name with a space, however it is written and however many
    shells stand around it (`git -C my\ dir reset --hard`, `bash -c "bash -c
    \"git -C 'my dir' reset --hard\""`), and one that `start "title"` starts.
  - What runs later or is handed on: `trap 'rm -rf x' EXIT`, `echo 'rm -rf x' |
    bash`, `bash <<< 'rm -rf x'`, and `if exist x del y` on Windows.
  - What stands behind options of `env` written together (`env -iC / sudo rm x`),
    what `parallel` runs, the second `-exec` of a `find`, and the text given to
    `iex` or `Invoke-Expression` in PowerShell.
  - In `cmd` a deletion written without a space (`rd/s/q x`, `del,x`), and
    `rd\x` or `del..\x` where a command begins, though not behind `if`, `for`,
    `call` or `start`.
- **In a goal more of what a line does is followed to its folder.** A function
  is judged from each folder it is called in, a `trap` from each folder the
  line comes to, and what is written into a shell (`echo 'cd /other && rm x' |
  bash`, `cat <<EOF | bash`) from the folder it starts in. What `echo`, `find` or
  `ls` hands to `xargs` is read the way `xargs` splits it, `cmd` is known to
  separate paths with `,`, `;` and `=` too (`del "C:\goal\x",C:\other\y`), and
  `find -execdir` to begin in the folder above. A deletion through `parallel`
  is always asked about in a goal.
- **A protected place named by a short path is asked about.** When the
  assistant works in a folder and names a file from there (`../x`, or a link
  called `out` in your project), it asks when the place that path reaches is
  protected. Before, such a build was refused with no way to allow it.
- **Every question about a protected place says so.** It names the place, why it
  is protected and, for a link, where it leads, also when something would be
  written there. Before, only a question about reading did. When a text to be
  written mentions such a place, the question says what it mentions.
- **A yes to a link into a protected place is for that once.** A link can be
  pointed elsewhere later, so you are asked each time, and a yes an earlier
  version remembered for such a link no longer counts. A file in a home folder
  or a project that is itself behind a link is as a rule still asked about
  once: what is remembered is the real place.
- **On a Mac a rule of yours with the word "private" no longer asks about
  every temporary file.** macOS keeps those in a system folder of that name.
- **When a file or folder you give cannot be used, the message says why in
  words**: nothing is there, this account may not open it, it is a folder and
  not a file. Before, forms, tables, books, the diary, copies and places
  could show the system's own text (`open /x/y: not a directory`).
- **Making subtitles again does not cost you the ones you have** if it fails or
  is stopped: the new file takes their place only when it is finished. If it
  cannot be put there, the finished subtitles are kept and the message says
  where.
- **A link is not written through into a protected place** when it waits under
  the name of the subtitles, or in a game's evidence folder under a name the
  game engine gives its pictures. The trial run is then refused.

## 2.0.3 (2026-12-24)

No model works before you accept the terms, installing is asked about however
it is done, and npm tools start on Windows from where Node puts them.

- **No model works before you accept the terms, and the assistant fetches
  nothing by itself.** The
  assistant wrote its greeting with the model, fetched a missing model and
  finished learning left from the last run while the agreement was still on
  screen. All of it waits now. `ingest`, `promote`, `places -read`,
  `rewrite-paths` and `mic-test` say to accept first. Two things you start
  yourself do not wait: setup comes before the agreement and installs what
  you press, and `pn-scripts-assistant update` asks GitHub for the newest
  version.
- **A command that installs a program is asked about every time**, as the
  Permissions screen says: `pip install`, `npm install -g`, `flatpak`,
  `winget`, the systems' package managers, `make install`, a script fetched
  straight into a shell. Before, one ran unasked once you had allowed
  commands. What a project installs into its own folder, and a program run at
  once without being installed (`npx`, `uvx`), are asked about like any other
  command.
- **A command that deletes is recognised with something in front of it too**:
  a setting (`A=1 rm -rf y`), a word of the shell (`then rm`, `eval rm`), a
  program that runs another (`env -u A rm`, `flock`, `find -exec`), a
  redirection (`timeout 30 2>/dev/null rm -rf y`), a value worked out on the
  spot (`OUT="$(pwd)/x" rm -rf y`) or a quoted name with a space in it
  (`git -C "my dir" reset --hard`, and on Windows
  `& "C:\Program Files\Git\bin\git.exe" reset --hard`).
- **In a goal, a deletion outside the goal's folder is recognised in more
  lines**: by the path it names, counted from the folder a `cd` in the same
  line leads to (`cd /other && rm -rf x`), and with a list in braces
  (`rm -rf {build,/other/x}`). When the line does not show what is deleted
  (`rm -rf $(cat list)`, `cat list | xargs rm`), it asks too, even if that
  turns out to be in the goal's folder. `rm -rf build` and the like go on
  without a question. What it does not see is in the known limits.
- **A very long command line is asked about**: one over 64 KB is not read at
  all. So is a shorter one that takes too much to read through, and one the
  assistant fails to judge.
- **Your rule about committing and pushing holds however it is written**:
  `A=1 git push`, `timeout 60 git push` and `sudo git push` are pushes too.
- **Memory that cannot be read is said, not shown as 0 GB.** Settings and
  Models no longer call every model too large for such a computer, and
  recommend the small one setup suggests.
- **Windows: npm tools start from `C:\Program Files`.** `npx` for an MCP
  server, or an agent installed with npm, did not start when its folder and
  one of its words both had a space.
- **Windows: any task reaches Claude Code and Codex installed with npm.** A
  task with a quote, an `&` or a second line was refused. The task goes in on
  their standard input now, on every system, so it is not in the list of
  processes either.
- **Windows: a path with no drive letter is checked by where it leads**, like
  any other path.
- **A yes about a project covers only the rules it was given for.** A build
  could write into a folder in it that another of your own rules protects.
  A link to the knowledge folder is no longer asked about.
- **Business: a file published to an office is the one that was looked at.**
  One swapped for a link to another in that moment is refused.
- The brain's settings file is said to be sealed. Setup and the Privacy page
  still said "in plain text". A key typed in setup opened from Settings is
  sealed as it is written; before, it stood readable until the next start.

## 2.0.2 (2026-12-23)

New terms of use, a Bulgarian Permissions screen with no English left, and
the fixes of a security sweep. After updating, the program asks you to
accept the terms once more; nothing else to do.

- **On Windows, the computer's memory is read.** It never was: setup
  offered a Windows computer with 32 GB the smallest model, said it had
  "0GB of RAM" and advised a paid service, and Settings showed "0 GB of
  memory" and called every model larger than the computer's memory. Setup
  and the running program now read what Windows reports and choose and
  judge by it, as on Linux. Where setup cannot read the memory, on any
  system, it and the checker say so, suggest a small model with the reason,
  and call neither the computer nor any model too small or too large. A
  model setup chose before stays until you choose another under Models.
- **Terms of use, version 2.** Version 1 said the assistant acts without
  asking first. That stopped being so for a new install in 1.6.0: it asks
  before it changes anything you have not allowed. The terms now also name
  what is asked every time whatever you allowed (sending mail, installing
  or removing a program with its own tools, a command it recognises as
  deleting or as one that cannot be undone), say that a command you
  have allowed can still do such things in a way it does not recognise, and
  that goal mode has an agreement of its own. Version 1
  also called the whole program MIT; since 2.0.0 the Business part has a
  licence of its own. The new terms say both, that a new install starts in
  private mode, and that a Pro key is checked with Freemius about once a
  day. Whoever accepted version 1 is asked once more, at the first start
  after the update.
- **The Business part is under the Elastic License 2.0**, unchanged, in
  place of a text of our own: you may read, build, audit and test it; the
  licence key check may not be moved, changed or switched off, and the
  software may not be offered to others as a hosted service. Everything
  else stays MIT. The README, the notices, the Business guides and the
  Debian and winget packages name it.
- **The Permissions screen in Bulgarian has no English left.** Six lines
  that say what a capability can send (asking your own Claude, a coding
  agent, research, checking claims) were shown in English, and so were the
  names of the 152 built-in skills and the five playbooks. Each is now said
  in Bulgarian, and mail says whose server it goes to. The private mode
  has one Bulgarian name everywhere, „частен режим“.
- **A link is asked about by where it leads.** Writing or editing through a
  symbolic link was judged by the link's own name: a link in a project that
  led to an SSH key, to the assistant's own files, or to a file not made
  yet, was written with no question about the protected place. Protection
  now follows links the way the system does, so `project/d/../x` with `d`
  a link into another folder is asked about as the place it really is. A
  protected folder is asked about as itself too (by its own name, or
  through a link to it), and on Windows a junction is followed like a
  link. The
  document editor, the browser tool's page photograph, the two game
  builds, subtitles and putting a file back check the place themselves as
  well, and putting back the most recent change asks you to name the file
  when that change was to a protected one. A very long text that begins
  with a slash (a source file that starts with a comment) is no longer
  walked as a path: a file of 275 000 characters took a minute to be
  asked about.
- **On Linux the window stays on the program's own addresses.** A script, a
  link, a form or a refresh in the page could take the window to another
  site, which without an address bar looks like the program. No way to put
  such a thing into the page was found; the Windows window has refused this
  since 1.0, and the Linux one does now. A web address you press opens in
  your browser; one that nobody pressed goes nowhere.
- **On Windows a batch file is started only with plain words.** A `.bat` or
  `.cmd` file is run by `cmd.exe`, which acts on quotes, `%`, `!`, `&`,
  `|`, `<`, `>`, `^` and new lines in what it is given, so a word from a
  model or from an imported list of servers could run a command of its
  own. Such a start is now refused, with the file and the number of the
  word named, and so is a batch file in a folder whose name holds one of
  those characters, a program whose name ends in a dot or a space, and the
  same start asked for as the administrator.
  One consequence: a coding agent installed through npm (`claude.cmd`,
  `codex.cmd`) is refused a task that holds one of those characters or
  more than one line. Before, such a task could reach the agent changed,
  or run a command of its own. The agent's own program (an `.exe`) takes
  any task. Asking your own Claude is not affected.
- **Smaller fixes.** Undoing a code change that is not kept any more no
  longer shows a folder path in its answer, and neither does an acceptance
  of the terms that could not be saved. A refusal to publish a file to an
  office no longer says which rule protects the place. The local server refuses a
  Host value whose port is not a number. The README, the installing guides
  and the doctor's README say what the program does today: it asks by
  default, `apt` recommends `xdotool` and `espeak-ng`, setup installs
  Ollama.
- **Checked again, unchanged:** the pinned Ollama 0.40.17, its four
  archives, sizes and SHA-256 digests, read from the release on 23.12.2026.

Not in 2.0.2: the batch rule is proved with a real batch file on a Windows
runner, not with the coding agents themselves; handing an agent its task
on standard input, which would lift the refusal, is not built. The folder
of an office on FAT, exFAT or ReFS drives stays as the known limits say.
The notes of the sweep are in SECURITY.md.

## 2.0.1 (2026-12-20)

Fixes from an independent review of 2.0.0. Nothing to do when updating.

- **A copy of the office folder is never taken for the folder.** 2.0.0
  followed the office folder to another place when that place held the same
  office, signed and current. A plain copy qualified: a backup put back, a
  snapshot, or the folder copied elsewhere. On the administrator's computer
  a removal then landed in the copy while the real folder still listed the
  person, and pointing the path back left the office away; members wrote
  their log lines into the copy, where the office never saw them. Now the
  folder is followed only when it is the very same folder on its disk, as
  the system knows it (renamed, or reached through another path), never a
  folder that only holds the same files. A share mounted or mapped again
  under another name can count as another folder: mount or map it back
  where it was. An office from 2.0.0 learns which folder is its own at the
  first look after the update that finds it at its place. The guide's
  section "The folder moved" says this.
- **Leaving with a long backlog no longer stops the program.** When a member
  leaves after the folder was away for long, what the assistant did in the
  meantime is read and counted without holding the office's other work, and
  counted in one question to the brain's record. The office's log also gets
  up to 5000 of those lines, as 2.0.0 said: it got only the first 200, and
  the rest were not counted at all.
- **A word after a cut licence key stays.** A licence key cut short, then on
  the next line a word of exactly the missing length followed by a comma or
  a full stop ("Thanks,"), took the word out with the key. It stays now:
  the last character of a real key is always A, Q, g or w. A word that ends
  in one of those four is still taken out with the key, the safe way.

## 2.0.0 (2026-12-20)

- **Business: one office for a company's assistants.** For a company in
  which several people each have the assistant on their own computer. One
  of them starts an office with a licence key and a folder every computer
  can reach (a network share, or a folder the company already syncs); the
  others join it after seeing whose office it is, comparing its fingerprint
  with the administrator's and reading what joining means. The page is
  **Business**, under More sections. A key comes from PN Scripts:
  office@pnscripts.com.
- **What an office adds.** Rules that reach every assistant and have no
  switch in the program on a seat (removing or overwriting the office's
  file on a computer does not shed them; a person can leave, and that is
  written to the log): rules in words, groups of tools off for
  everybody, "private only", and whether a log is kept. Approval rules: for
  sending, publishing, saving code, changing files, buying and deleting,
  the office says whose yes is needed besides your own; the card says who
  it waits for, the action runs by itself after their yes, and a refusal
  comes with their note. A shared library of documents and skills,
  published once and read on every seat, named as sources in answers. A
  log of what each assistant did (the tool, the time, how it ended, one
  short line that is the program's own sentence about the tool; never what
  you say, never its answers and nothing a use of a tool carried), signed
  line by line, checked on the page as "intact", "broken at line N" or
  "cut after line N", and saved as CSV. What the card of an action that waits for an approval says
  is written to the office folder for the approvers, and can include the
  text to be sent; the notice before joining says so. Files in the office
  folder are signed, not encrypted.
- **What an office holds to.** The administrator accepts the request whose
  fingerprint the page showed, which the person asking reads out from their
  own page; a request changed in the folder after that is refused, and a
  computer is a seat only under its own key. A computer whose office file
  is deleted or damaged keeps the office's rules and can send nothing for
  approval until it leaves, which the administrator reads in the log (when
  the folder is away at that moment, as soon as it can be reached again), or
  leaves and joins again. This hold is as strong as the lock on the
  assistant's own data: its key is kept in the keyring of the same user
  account, and somebody who takes it there and edits the data with other
  tools can remove it. The administrator compares the
  fingerprint of whoever asks to join before accepting, and the page says
  so; the number of a removed seat is not accepted again. An office folder
  that became a link to another place is treated as away and never
  followed, unless that place holds the same office, signed by its key and
  no older than what the computer believes: a share that came back at
  another place is then taken there, and the log says "folder moved". Lines
  that wait longer or in greater numbers than a computer keeps (30 days
  after leaving, 5000 while the folder is away) are counted in one line of
  the log, never dropped without a trace. An approver's yes or no is a log line of its own kind. A request for approval says where it goes and
  what is attached first, says when it was cut and by how much, and what
  is carried out after the yes is exactly the call that was approved; a
  rule added while a card waits is waited for too. A seat keeps the newest
  library entry it has seen when the folder offers an older one or none. A
  shared skill cannot take the name of a built-in procedure or a tool. An
  office is started only in an empty folder that is not a protected place.
  A licence key is taken out of everything the program writes down by its
  shape (whole, or wrapped over lines), on computers that never held it
  too. A test key is believed for
  at most 62 days. The end of a licence is judged by each computer's own
  clock, and a seat that sees the end writes it as its last line.
- **The other pages say what the office decides.** A group the office
  switched off is shown as off by your office on More tools and System;
  Settings shows private as the mode in force with the reason while the
  office keeps it, and your own setting returns when it no longer does;
  Documents names the office's shared folder; Skills names skills from
  your office; every waiting card says "waits for" and who;
  and a number beside Business says how many requests of other people wait
  for your approval.
- **Everything that is free stays free.** With no office nothing changes:
  no account, no key, the same pages. When a licence ends, the page says
  so 30 days ahead, everything keeps working for 14 days after the last
  day, and then only the office's functions stop; everything of your own
  stays where it is.
- **Where to read more.** The guide is `docs/guide/business.md` (and
  `business.bg.md`); the assistant also carries a short one and answers
  questions about an office from it. An office is managed by people on the
  Business page only: the assistant has no tool that starts, joins,
  changes or reads one.
- **Fewer tools offered, and nothing you rely on removed.** The model is
  offered 58 built-in tools by default where 1.6.0 offered 62, and 95 with
  every group on where it was 99 (measured as sent to a local model: 45,170
  bytes of names, descriptions and argument lists by default, was 45,805).
  Two families are one tool each now: `pdf_form` (read the fields, fill)
  and `integrations` (list, read, switch on, find and add). What you are
  asked to agree to, what a standing permission covers and what the record
  says are unchanged: each is still the older tool by its own name.
- **No group of tools leaves.** 1.5.0 said five groups might be removed in
  2.0.0 if they were not used (projects, hiring and games; originality
  checks; invoices and VAT; lessons and quizzes; subtitles). Since 1.6.0
  each of them has a profile that switches it on, and a group with a
  profile stays. All nine groups stay, switched on by the profiles that
  need them or by hand, and the page no longer marks any as planned to
  leave.
- **The older tool names stay.** 1.5.0 said they would go in 2.0.0. They
  were measured first: a name that is not offered is not sent to the model,
  so removing them would save nothing and would break a skill, a rule or an
  automatic task that names `list_todos`. They still run, and so do the
  six names of the two tools folded now (`pdf_form_fields`,
  `fill_pdf_form`, `list_integrations`, `read_integration`,
  `activate_integration`, `acquire_integration`).
- **`stop_leftover` is removed, as announced.** The assistant lists
  processes left running and stops none; the Stop button beside each on the
  page What it runs on stays. A brain that still names it (a count, a line
  of the record, a standing permission, a question left waiting) opens as
  before: the count marks it "Removed in 2.0.0", and a yes to a waiting
  question for it stops nothing.
- **A skill of yours called `pdf_form` or `integrations`.**
  The name now belongs to a built-in tool and the skill is no longer
  offered: rename it on the Skills page.
- **Fixed: with "Answer small talk with a quicker model" switched off, the
  assistant can do things again.** Switching it off pins one model for every
  turn, and from 0.2.0 to 1.7.0 that model was handed each turn without its
  tools: it answered, and could write no file, add no to-do and send
  nothing, with no word of why. It is now offered its tools exactly as with
  the switch on.

Known limits: an office was tried in tests and with three assistants on one
Linux computer sharing one folder; shares on Windows and macOS,
mapped drives and remounted volumes were not tried in practice. The office's
key stays on the administrator's computer and cannot be moved from the
program. The whole list is in Known limits, "Business".

## 1.7.0 (2026-12-19)

- **The phone as an app.** A connected phone can now keep the assistant on
  its home screen, tell you when an answer is ready or something waits for
  your yes, take what you say through its own microphone (turned into text
  by your computer, up to a minute at a time), and send a photo or a
  document from its camera and files into the conversation. Still nothing
  leaves your home network: there is no account, no relay and no
  notification service of Google or Apple, so notices come while the app is
  open or was left a short while ago.
- **A certificate for your home only.** A phone installs an app only from
  an address it trusts, so the computer can now vouch for itself, when you
  ask it to in Settings, Phone: it makes a certificate that is able to
  vouch only for addresses of a home network, never for a site on the
  internet, and the phone installs it once in three steps shown on the
  phone. Without it everything works as before, in the browser.
- **Pro: a workbook for the accountant.** Under a period's VAT on the
  Invoices screen, one button keeps the period as a new .xlsx file in your
  documents folder: the VAT by rate with the result, the sales and the
  purchases. The same numbers as on the screen; a working list, not a VAT
  return. The summary itself stays free.
- **Pro: notes away from home.** When the phone cannot reach the computer,
  the app has a place for a note. It waits on the phone and goes to your
  list the next time the phone reaches the computer.
- **A brain on a stick that was pulled out and put back is followed.** A
  brain moved off such a stick to the home folder is found and opened, and
  a network folder that stopped answering no longer delays the others.
- A new guide, "The phone as an app", in English and Bulgarian.

Known limits: installing as an app and notices were checked in Chrome with
a phone's screen size on Linux, not yet on a real Android phone or an
iPhone (the guide has the iPhone steps as Apple documents them). Approval
from the lock screen is not there yet. Photos and documents from the phone
are ordinary files in the folder from-phone (25 MB each, 2 GB in all), not
sealed like the memory. The certificate's limit to home networks is applied
by the program that checks it: Chrome does. The whole list is in Known
limits, "The phone as an app".

## 1.6.0 (2026-12-19)

- **A first run in three steps, not nine.** Setup now asks one thing, what
  you will use the assistant for (eight large cards, a search in English and
  Bulgarian, every profile a press away), while the assistant is prepared
  for this computer in the background with a real percentage, the time left
  and a Pause that stops at once. Continue keeps your choice and starts the
  program as soon as it can answer, where a first task and a phone follow.
  Every check, choice and fix of the old steps is still there, under Details.
  Parts that need the administrator password are never started by themselves.
- **A new icon.** The ring of the assistant's core with its orb, drawn for
  every size from 16 to 1024 pixels, in the Linux menu, the window, the
  Windows installer and shortcuts, the macOS app and the pages' tabs.

- **Its own typefaces, on every computer.** Setup and the program are now
  drawn in Inter, Manrope (headings) and JetBrains Mono (figures), compiled
  into the program with their licences (SIL Open Font License 1.1), so they
  look the same on Windows, macOS and Linux and never ask the web for a font.
- **It finds your brain, and never opens the wrong one.** A note of where
  the brain is that names a temporary folder, a copy, the trash or nothing
  at all is no longer believed: the program looks through the home folder,
  the drives plugged in and the folders you named, follows a brain you
  moved by hand (by its id and its contents, never a backup of it), waits
  for a drive that is not plugged in, and when it cannot tell which brain
  is yours it asks in a window that lists each one, instead of opening one
  or making an empty brain over one that is lost. `where` says which brain
  opens and why and lists every brain found; `where --undo` puts the
  earlier note back (each one is kept for 30 days); `where --compare`
  compares two brains by what they mean, not by their bytes.
- **Nothing is lost when the drive is pulled out mid-conversation.** What
  you say is written to a journal on this computer first and then into the
  brain; while the brain cannot be written the conversation goes on, one
  line at the top says so, and everything is written into the brain once
  when the drive is back or the program starts again, never over anything.
- **It keeps track of where things went, quietly.** A brain or a skills
  folder moved while the program runs is followed (the program starts
  again on the brain between answers, never in one), the note of where the
  brain is is put back when something deletes or breaks it, and each of
  these is said in one line, once, with a way to put the note back. Once a
  day it looks through the computer for brains and skills at the lowest
  priority, within 5 % of one processor core, and stops while you use it,
  on battery or when the computer is busy. A brain moved off a stick that
  was pulled out and put back while the program ran is followed too.
- **A drive away, a brain copied back, a conversation of another brain.**
  When the brain's drive is not plugged in and the same brain is somewhere
  else (a copy, a backup, the trash), it asks which to open instead of
  waiting in silence, and says that closing the window waits for the drive.
  An empty drive that is plugged in is no longer taken for one that is not.
  `move` refuses while the brain is open and holds it while it is copied. A
  brain copied back onto its drive while the program runs is opened again
  only once it is all there, database and its write-ahead file. A message in
  a conversation the brain open now does not hold begins a new conversation
  there, said in one line, instead of being refused.

- **Lighter to open from a phone, and tools that say when a call cannot be
  read.** The page, its styles and its scripts are sent through gzip to a
  browser elsewhere that reads it, and each script is asked for by an
  address that changes when the script does, so a second opening fetches
  none of them again. Eleven tools that went on as if nothing had been
  asked when their arguments could not be read now say so. The Pro card
  shows which key is in use by its last characters. The program's own
  tests can no longer reach the account they are run under.
- **Only your own words approve what is waiting.** Saying yes out loud to a
  waiting change ("approve what is waiting") ran in any turn in which the
  model named it, so a page or a file the model had read could tell it to
  approve its own change. It now runs only in a turn whose words ask for it.
- **Default models, measured, from one table.** The models setup installs
  were measured on four processor threads without a graphics card, against
  the newer `qwen3:4b` and `qwen3:8b`, and stay as they were: `llama3.2:3b`
  where the system reports 8 GB to under 16 GB of memory and
  `qwen2.5-coder:7b` from 16 GB. `qwen3:4b` answered every Bulgarian question
  with its own reasoning in English. `qwen3:8b` asks for its tools in the
  proper form, which the program does not need, and was not shown better in
  anything else; it is now in setup's list as a choice. What is new: one
  model for memory and documents on a new install, `bge-m3` (memory used
  `nomic-embed-text`), and one table that setup's recommendation, its list,
  what it downloads and what the Settings page recommends all read. A start
  that knows nothing of the computer now fetches `llama3.2:3b` (2.0 GB)
  where it fetched `qwen2.5-coder:7b` (4.7 GB). The notes under the models
  in setup's list say what was measured. README has the table of what it
  needs; the method and every number are in
  `docs/decisions/0012-default-models-for-1.6.md`.
- **An update keeps your models.** An install from before 1.6 goes on
  answering with the model it had and remembering with the model its memory
  was made with. The update downloads nothing and changes nothing; a test
  holds it to that. Setup asks for the memory model your own brain uses, so
  an older install is not sent back to setup for the new one; the `doctor`
  command and the pages that list what the computer has ask the same way.
  The `doctor` only reads the settings to learn that, and when the
  assistant's data is on a drive that is not connected it says so and counts
  any installed model for memory, instead of asking for a new one.
- **Fixed: Pro misread two of Freemius's real answers.** Removing a key that
  Freemius no longer knows kept it on the card and asked you to remove it
  "anyway"; it is now simply removed. A licence whose place on this computer
  Freemius has taken away kept Pro going for two weeks as if Freemius could
  not be reached; Pro now ends at the next check and the card says the key
  is no longer active here. Both answers were read from the live Freemius
  service, not from its reference.
- **Fixed: "tell me when I can restart" could show that it had ended before
  it said so.** The watch was marked ended a moment before its reminder and
  its line in the conversation were written, so the page could show "safe"
  with nothing said yet. The words now come first.
- **Fixed: memory compared with vectors of another model.** Memory vectors
  were told apart by their length only, so a settings file that named another
  memory model made every question be compared with what the old model had
  written, or skipped without a word. The brain now writes down which model
  made its memory and asks that one, whatever the settings name; a memory
  with nothing in it yet follows the settings. Moving to another model
  replaces every vector together or none, waits for anything that is being
  learned at that moment, and what is learned afterwards is written by the
  new model (it used to be written by the one the program started with).
- **Fixed: the model was loaded twice on every turn.** The call that gets the
  model ready at the start of a turn named no window, which Ollama reads as
  its smallest; a model answering with a larger one was loaded again small,
  then again large by the turn itself, and each load threw away everything it
  had read. Measured on four processor threads with `llama3.2:3b` and 15 to
  18 tools offered: the second to fourth question of a conversation made the
  model read 20,438 tokens before this fix and 15,806 with it.
- **The start of what the model reads no longer changes between turns.**
  Where things are on the computer, what is installed and how much is
  remembered used to sit in the middle of the assistant's description of
  itself, so one new memory made the model read everything after it again.
  They now travel with the question. Nothing was removed from what it is
  told. For `qwen2.5-coder` and `qwen3` the notes for a question are also
  sent with that question and not above the conversation: measured with
  `qwen2.5-coder:7b`, a turn offered the same tools as the one before read
  418 tokens where it read 2,565. `llama3.2` is sent its notes as before
  (in the new form two of eight answers came back malformed) and still reads
  its tools with every question: 14,670 tokens over the same three questions.

- **Private by default, a first run with no password, and its own Ollama.**
  A new install is private: the model answers on this computer, the web is
  not read, and your profile and memory go to no service. Setup recommends
  it and says what each wider choice sends; opening it is one switch in
  Settings, in the assistant's own window. **An install you already have
  keeps exactly what it had**: an upgrade changes nothing about what may
  leave, in either direction. To have the new default on an older install,
  switch *Private mode* on in Settings.
  In private mode Claude Code, Codex and Cursor's agent are now given
  nothing, and *Ask Claude* is refused, because each sends what it reads to
  its own service; before, work could reach them whatever privacy said. A
  key for a paid service typed in while privacy is private is kept and not
  used, and setup says so. Closing privacy also holds work that was already
  waiting: a task on the Code page keeps what it has done and is handed
  nothing more.
  On Linux setup no longer asks for the administrator password to install
  Ollama: the archive is unpacked by the program itself (it needed the
  `zstd` package before). The parts that still need the password are all
  optional and say so on their cards: listening, and the ones that are a
  system package. Where there are no user services to keep Ollama running
  (a container, some desktops) the assistant now starts it itself when it
  opens and stops it when it closes; before, such a machine opened setup at
  every start. An Ollama you run yourself is used as it is and never
  started over or stopped. Setup also finds the Ollama it installed on an
  account whose desktop does not have `~/.local/bin` on its PATH, where the
  model download used to fail.
  On Windows setup now installs Ollama too, for your account only, with no
  installer and no administrator (the release's standalone zip, about
  1.6 GB, its SHA-256 checked first), and the assistant starts and stops
  it. If you already have Ollama, that one is used.
  One new library is compiled in to read the archive
  (github.com/klauspost/compress, BSD-3-Clause; see THIRD-PARTY-NOTICES).
  See ADR 0011.
- **The first run, and connecting a phone (interface 2.0).** After the
  terms the window asks three short things, once: what it should help with
  (eight large cards, a search over all thirty profiles, *Show all 30
  profiles*), a first task (examples that fit what you chose; a press puts
  one in the conversation's box and sends nothing), and a phone, if you
  like. Each can be skipped and none is asked again.
  A phone is now connected by a QR code: *Pair a device* under Settings, Phone, or *Show the pairing
  code* in the third step, shows the code as a picture with the
  address in it, the typed code under it and the minutes it still works.
  The phone's camera opens the link, its page has the code filled in, and
  nothing is paired until you press *Pair it*. The code is in the part of
  the link a browser keeps to itself and leaves the address bar at once.
  When the computer has several network addresses you choose which one
  the picture holds; each is listed with the name of its connection. After pairing, the phone's page says which computer
  it is connected to and what is left to do.
  This also mends something: a first phone could not be paired from
  another device at all, because the assistant listened on the network
  only after a device was paired. It now listens for the pairing page, and
  nothing else, for as long as a code is on the screen, and stops when the
  code is used, taken back or runs out. Allowing the home network and
  closing it again take effect at once; no restart.
  A model being downloaded has a card with its real percent, a time only
  when the speed was measured, *Pause* and *Continue* (what has arrived is
  kept), *Details*, and *Hide* for one that stopped; it is in Settings and
  in the first run. A download is no longer cut after thirty minutes: it
  runs for as long as it keeps arriving, and one that sends nothing for
  ten minutes is stopped and can be continued.
  Not there yet, and said on the phone's page: notifications and approving
  from the lock screen, the phone's microphone, scanning inside the page,
  and working without the computer.
- **The conversation screen, finished (interface 2.0).** Under every
  finished answer there are three buttons: *Copy* puts the answer on the
  clipboard, *Repeat* asks the same question again (not while another answer
  is being written), and *Read aloud* has the assistant's voice read that
  answer; a second press stops it. When nothing will be heard, the line under
  the buttons says why: nothing that can speak is installed, the program was
  started with its sound off, or the voice is at the computer and you are on
  another device. One answer is read at a time, the voice reads the
  beginning of a long answer and the line says so, and in conversation mode,
  where every answer is read as it comes, the button says that instead. The
  answer to a choice you pressed has no *Repeat* (its number alone would be
  read as a choice of a later question), and neither has the note the
  program keeps where an answer never came; that note is now shown in the
  page's language. On a phone the three are icons.
  *Ctrl+K* (Cmd+K on a Mac) opens *Commands* anywhere, and so does the button
  in the conversation's head on a wide window: type a few letters to go to
  any section, start a new conversation, search the conversations, change
  the theme or the language, or open Settings for private mode. The arrows
  choose, Enter does it, Esc closes. A command only does what a press
  elsewhere on the page already does. The key works on a Bulgarian keyboard
  too. The button is shown where the head has room for it: on a narrower
  window, at a larger size of the text, or while the status has something to
  say, it is only *Ctrl+K* or is left out, so nothing in the head is cut
  short or pushed out because of it.
  On a phone the four tabs have an icon each, the Day tab shows how much is
  still ahead today and the Memory tab how many lessons wait for you. The menu screen
  says the same in words beside its sections (today, waiting, drafts), and
  on a connected device it has a block *This phone*: its name, what it is
  connected to, where it works, and *Disconnect this phone*, asked first.
- **Fixed: on a phone the status line was drawn over the line above it.**
  "online · the model is not answering" and "May use an online model" shared
  one place in the head; each has a row of its own now. On a computer the
  name of the screen is no longer squeezed out of the head while the status
  has something to say.

- **Setup installs Ollama 0.40.17 on Linux.** It was 0.40.11. The new
  release loads models on graphics built into the processor, which most
  laptops have, where the old one could fail with "Failed to allocate pinned
  memory". As before, it is one fixed release checked against its SHA-256,
  and an Ollama you installed or updated yourself that is newer is kept.

- **PN Scripts Assistant Pro, sold through Freemius.** Settings has a new
  card, *PN Scripts Assistant Pro*: *Yearly* and *Monthly* open
  the Freemius checkout in your browser, and the licence key from the mail
  is pasted there and activated. Pro adds five ready automatic tasks for a
  small business (weekly invoice summary, overdue invoices and polite
  reminders, month end list for the accountant, subscriptions and bills due
  next month, Friday review of the week), shown under *Ready with Pro* on
  the Automatic tasks screen. The key is checked about once a day; Pro
  keeps working 14 days without the internet and ends at the next check
  after a refund or cancellation. *Remove from this computer* frees the
  key's place for another computer. A licence copied from another
  computer, edited by hand or read with the clock turned back does not
  unlock Pro until a check confirms it. Nothing free was taken away, and a
  routine made with Pro stays yours when Pro ends. The program holds no
  secret key ([ADR 0010](docs/decisions/0010-pro-through-freemius.md)).
- Built with Go 1.26.12, which fixes GO-2026-7052 in `net/http` (found by
  govulncheck on 2026-12-11).

- **Empty places and errors say the next step.** An empty conversation
  shows *Where shall we start?* with four examples; pressing one puts it in
  the box to change or send, nothing is sent by itself. A question that
  gets no answer shows a card where the answer would be: the conversation
  so far is kept, *Try again* sends the same words once more, *Lighter
  model* opens Settings, and the program's own reason is behind Details. A
  page that cannot reach the program (stopped, the computer off or on
  another network, a phone away from home) shows *No connection to the
  assistant* with when it last could and *Try again*; what is typed stays
  in the box. An empty memory says what will appear there with *Add a
  folder*, and *What I did* says that every action will show there with
  whether it can be put back.

- **The Settings screen, in plain words.** *Model for conversation* shows
  cards instead of a list of names: the recommended model for this
  computer, the one in use, another light one and a larger one, each with
  whether it fits this computer, how quick it will be and how large it is,
  and one thing to press (Use, Download). A graphics card is known only
  once a model has answered on it, and the screen says so until then. A
  download that does not finish is said on its card. The names and the
  older lists of models are behind Details. *Appearance* chooses the theme, the language
  of the page and the size of everything on it, each kept on the device it
  is chosen on. *Privacy* is two switches (private mode; a company's model,
  asked about once more before it is allowed) and *When to ask you*.
  *Voice* has what it answers to, a woman's, a man's or a robot's voice,
  how fast it speaks (0.9, 1.0 or 1.2 times its own pace, new) and *Try
  the voice*. *Phone* lists the paired devices with *Disconnect*, and
  leads to connecting one. The older settings cards that were under System
  are under *Details: more settings* at the bottom. On a paired phone the
  screen shows how the page looks there, what is set on the computer (read
  only) and *Disconnect this device*.
- **A paired device can take itself away.** A phone that only asks and
  reads could not disconnect itself; now any paired device may, itself
  only. What lets the assistant do more on this screen (private mode off,
  a company's model allowed, asking less) is taken from its own window
  only, as before (ADR 0009, decision 12).
- **The System screen, for advanced use.** *More skills* lists the groups
  of tools that are off until switched on, each with how many tools it
  holds, the profiles that switch it on, why it is on or off now and how
  often it was used. *Connections with other programs* says each
  integration in one plain state with the one thing to do: *works* (stop
  it), *waits for you* (Approve shows what it runs before the yes; one
  changed in the program it came from asks again), *not signed in* (Sign
  in), *stopped* (start it), *found* in another program (Bring in), with how
  often each was used. On the right: the profiles, *Model for each task* in
  plain words (Quick or Careful, on this computer or your key; the names
  behind Details) and *Connection with Claude* (what Claude Code, Claude
  Desktop and Cursor may ask, and connecting Claude Code after showing the
  line it writes). Activity, the computer's load and what it knows are
  under Details at the bottom (the older settings moved to Settings). A paired phone sees what
  is on and switches nothing.
- **Safety: connections are the window's own.** Approving, starting,
  stopping or bringing in an integration, giving it a secret and signing in
  to one were open to any program on this computer, and a phone paired with
  every right could approve and start one. Now only the assistant's own
  window may do these (ADR 0009).
- **Safety: what a program may be made to do is the window's own.** The
  standing answer on a program's card (always, ask, never) and *Use other
  programs again* were open to any program on this computer, and to a
  device paired with every right: a program could allow itself and lift
  your Stop. Now only the assistant's own window may do these, and *Always
  for this program* on a waiting card is the window's too: a paired device
  approves or rejects this once. *Stop using other programs* stays one
  press for anything here and for any paired device (ADR 0009).
- **Safety: only the window lets it do more.** A phone or tablet paired
  with every right could give a tool a standing yes, set the assistant to
  act without asking, switch a protection rule off, switch goal mode on or
  open privacy. Now these are given in the assistant's own window only. A
  paired device still narrows: a never, a yes taken back, asking more, a
  protection rule switched on, Stop, and approve or reject of a waiting
  card, this once. Its pages no longer offer the choices that would be
  refused (ADR 0009).
- **Safety: switching back on is the window's too.** What you switched
  off, a paired device or another program on this computer could switch
  back on. Now only the assistant's own window may: a tool or a part of
  the machine under *What is on this machine*, the daily look for a new
  version, a suspended specialist, a skill that is off, and switching
  off, changing or removing a rule that stops an action or asks first.
  The same for what a specialist may use (a tool more, something taken
  out of what is never theirs to do, a change of seat that does either,
  putting one you narrowed back to what it shipped as), for confirming a
  hire by its button or on a card (a project that needs a new specialist
  still takes that one on when it is started), for the seats of the
  organisation, and
  for choosing which copy of the memory is opened next. Switching these
  off, narrowing them, and writing a new rule, stay open to a paired
  device as before. A paired device may still tighten which files are
  asked about, and can no longer put back an exception you took away at
  the same moment. When something is refused on a paired device the page
  now says so in its own words, in English and Bulgarian: not from this
  device, given in the window at the computer, and what you can still do
  from there (ADR 0009).
- **Safety: a line break in a setting no longer writes a setting.** The
  settings file and a specialist's file are read a line at a time, and a
  value that carried a line break wrote lines of its own: a program on
  this computer, or a paired device, could set the assistant to act
  without asking at its next start by switching off a thing with such a
  name, or put a suspended specialist back to work through its
  description. Every value is written on one line now (ADR 0009).
- **Fix: asking more from a paired device.** With the setting written by
  hand in other letters in the settings file (`Everything`), a paired
  device was refused when it chose to be asked more.
- **Automatic tasks.** A new section for work that repeats by itself:
  every day, on days of the week, on a day of the month or every few hours.
  Write in your own words what it should do, or start from a ready template
  (contract renewals reminder, a weekly copy of the memory, learning the
  new documents in the folders, the morning mail summary). As everywhere
  else, anything that sends, moves or changes something waits for your
  approval unless you allowed it without asking: the run says *waits for
  you* with *Approve* and *See*. A run the computer missed
  is caught up once and says why it was late; a run never starts twice,
  gives way to a question you are asking, and has a time limit. Reading
  folders and work done by a model wait for your quiet hours when you set
  them. *Latest runs* keeps what each run found. Tasks are set up in the
  window on this computer; a paired phone sees them and approves what
  waits. The morning mail summary switch on the Mail screen is now this
  task, and the next run of each task is on the Day screen.
- **The Code screen: the assistant's own coding agent.** Choose a folder,
  a model (one on this computer, or one reached with your own key, as your
  privacy setting allows) and how far it may reach (*Only reads*, *Changes
  the folder*, *Full, asks every time*), then write the task. It works in a
  copy of the folder: every command started there, the tests included, can
  write only in the copy, which the kernel enforces on Linux, and the tests
  run without the network and without your other files (asked before every
  run where that cannot be done). Every command it wants to run is asked,
  every time. Files that look like passwords or keys are not given to it.
  The program runs the project's own tests after the last change; the
  steps, the test result and every changed
  file line by line wait on the screen with *Accept the changes*, *Ask for
  a fix* and *Cancel*. Nothing reaches the folder before *Accept*, a file
  you changed there meanwhile is never written over, and every accepted
  change can be taken back with *Undo*. The same task can go to Claude Code,
  Codex or Cursor's agent when privacy lets the folder leave the computer;
  they also work in a copy and wait for you. The
  previous Code entry (other programs) is under *More sections*.

- **The Mail screen.** New mail sorted under *Waiting for a reply*,
  *People*, *Newsletters* and *Suspicious*, with their counts, a summary of
  the period and when it was checked; "draft ready" beside every message
  that has a reply waiting. The draft is beside the list with the last
  check before sending; when it speaks of an attachment it does not have,
  *Attach a file* comes first and *Send without a file* second. Files can
  now be attached to a draft and go with it. A suspicious message shows
  what the check found (in Bulgarian too), its headers on request, and
  *Move to spam*, which moves exactly that message to the spam folder on
  the server and writes it in What I did. Only the assistant's own window
  can now send a draft, change one or read the mail list: before this,
  another program on the computer could press Send on a waiting draft.

- **Goal mode asks once for what it installs.** On an assistant that asks
  (any setting but *Never, just record everything*), a goal worked on alone
  stopped at its first install. Now it asks once at its start, on one card
  listing the programs its plan will install, with their size and source;
  after your yes it installs those and nothing else, and goes on to its
  report. The files a goal writes in its own folder are no longer asked
  about one by one. Switching goal mode on, letting more leave the
  computer, changing the quiet hours, switching on the morning mail summary
  and the resources policy can now be changed only in the assistant's own
  window, not by another program on the computer; everything else in the
  settings is as before.

- **It asks before it acts.** A new assistant asks about anything you
  have not allowed, writing to an online calendar included, and sending
  mail, installing, removing and deleting wait for your yes every time
  (Permissions, „Кога да ви питам“: *About anything new*). The choices are now the ones of the
  new Settings: *About everything*, *About anything new*, *Only about what
  matters* (new: files it writes are kept for undo and written without
  asking, except its own settings and files that start programs; everything
  else asks as before) and *Never, just record everything*. An
  assistant updated from an earlier version keeps what you chose; one that
  was only ever on the old default (acting without asking) now asks about
  the new and says so once, with the way to choose. How much it asks and
  which files are protected can now be changed only in the assistant's own
  window, not by another program on the computer.

- **Interface 2.0, fourth part: Day and tasks.** Today in time order:
  appointments in its diary and in your online calendar, reminders, to-dos
  due today or overdue, and automatic tasks that come round; then the next
  seven days. A reminder has Done (it is not said) and Snooze 1 hour; New
  reminder sets one by day and hour. A calendar entry waiting for your yes
  is at the top with Save and Refuse, and the screen says plainly whether
  calendar entries wait for a yes or are written without asking (as chosen
  under Permissions). Beside it, the to-dos with a field for a new one, and
  the calendars with when each was last read (the online one at most every
  five minutes, or on Refresh) and why one could not be read; a switch
  hides a calendar on this device. Fixed on the way: a reminder moved while
  it was being said could be marked said and never come back.
- **Interface 2.0, third part: Memory.** What it knows, each fact with
  where it came from (a conversation, a document by name, or you), when it
  was learned and how often it was used; search it, or show only what came
  from conversations or documents. Correct a fact (the old wording is kept
  behind the new), Forget it with Undo, approve what waits one by one or all
  at once, and write the whole memory out to a file in your Documents
  folder. Beside it, what it did: each action says whether it can be put
  back, and a file it wrote or edited has Put back, which says what it will
  do first and is itself kept; a file changed again since, and a protected
  file, are not put back from here. An answer given on a paired phone is
  marked as approved from the phone. Beside the conversation, the facts the
  last answer used and what this conversation can put back.
- **Interface 2.0, second part: Documents.** Every document it learns from,
  with its state in plain words: ready, being read (and how far), a picture
  with no text, needs a password, did not open. Drop files on the screen (or
  press to choose them) and they are kept in its knowledge folder and read
  at once; add a folder by its path. Pause holds all the reading, also over
  a restart, until Continue; Read again tries again what did not open. A
  document opens beside the list, with the places an answer cited lit and
  its page named; ask about it right there, and the question and the answer
  are kept in the conversation too. A scanned PDF can have its text
  recognised on this computer with one press, and is then searched like any
  other. A file with a password is said to have one; opening it with the
  password is not there yet. The program's own guides are not listed among
  your documents. Asking about a document in the knowledge folder no longer
  asks for permission as if it were the brain's own secrets.
- **Interface 2.0, first part: light and dark, a column of sections, the
  conversation with its sources.** Light, dark or as the system says, chosen
  in Settings and kept on each device; both have the same lit look. A column
  of sections (Conversation, Memory, Documents, Day and tasks, Mail, Code,
  Automatic tasks, Profiles, System, Settings) with every other page one
  press away under More sections, your conversations with a search, and
  whether it works without the internet. The conversation shows the steps
  of an answer while it works with Stop beside them, numbers that lead to
  each source, and the sources of the last answer beside it. A question
  waiting for you says whether what it asks can be undone. Attach a file by
  its full path from the message box. Technical details (the model, the
  words it read) are under Details. On a phone: a menu screen, and
  Conversation, Day, Documents and Memory at the foot of the screen. The
  world of panels is no longer started; the old command centre's measures
  are on System.
- **Profiles: say what you use it for, several at once.** Thirty profiles in
  five groups (work, tech, learning, creative, home and personal), or
  everything. Chosen at the first start, on the new Profiles page (with a
  search) or in the Profiles block on System. A profile offers its skills
  first when a request fits them, and switches on the groups of More tools
  its work needs: Small business and Accounting switch on invoices and VAT,
  Developer and Games switch on projects, hiring and games, Teacher and
  Pupil switch on lessons and quizzes. A change works from the next message,
  without a restart. Your own switch on System still wins both ways, and no
  profile switches on a browser signed in as you or administrator rights.
  Only the assistant's own window, at this computer, can choose a profile.
- **Fourteen new built-in skills, English and Bulgarian**, so every profile
  has at least five: assessment rubrics, messages to parents, school essays,
  a sales pipeline and follow-ups, performance reviews, backups and tidy
  files, making a decision, exporting images for web and print, a video
  script and storyboard, 3D models ready to print, planning a big purchase,
  travel delays and claims, a garden calendar by season, and the first steps
  after a car accident. 152 skills in the pack.
- **A setting saved at the same moment as a switch no longer undoes it.**
  About twenty places (the settings form, mail, calendar, voice, model,
  privacy, permissions, quiet hours, skill folders and the spoken settings)
  wrote back a copy of every setting taken a moment before. A group of
  tools switched off on System at that moment came back on at the next
  start, and two saves at once could fail outright. Every setting is now
  changed and saved in one place, one at a time. The model chosen for
  memories is now written down when the memories are re-indexed.
- **Ask a document a question and get the passages that answer it, with
  their page.** Reading a document can now take a question: the whole
  document is cut into passages of about a thousand characters, every one
  is matched against the question, and only the best five go to the model,
  each with its page (PDF) or its number. A clause on page forty of a long
  contract is found, where reading it whole stopped at 200 KB, and the
  answer is shorter to read, so it comes sooner on a computer without a
  graphics card. Each passage is its own source: the list under the answer
  says the file, the page and the sentence that matched.
- **Bulgarian words are matched in all their forms.** "предизвестие",
  "предизвестието" and "предизвестия" are one word to the search (a light
  stemmer after Jacques Savoy, with four changes for the words contracts
  and invoices are full of). On a check of thirty questions over four
  Bulgarian documents, the passage that answers is first for 26 and among
  the first three for all 30; without the stemmer, 21 and 24.
- **Everything it learns from is searched for passages, with their file and
  page.** The documents in the places it reads are cut into passages and
  kept in its sealed memory, read again only when a file changes and let go
  when a file is gone. Asked a question about "my documents" without naming
  one, it searches all of them; a question also gets up to two passages
  that come close (one when spoken), each with its file and page, listed as
  sources under the answer, by the same rule as memory: to a model on this
  computer, or to a hosted one only with privacy set to open. Protected
  files are never read into it, and a file protected later is no longer
  found. The passages are embedded with the model bge-m3 when it is
  installed in Ollama (nothing is downloaded for it), only while nobody is
  waiting: a question stops the work and it carries on afterwards. Without
  that model the search goes by words, and says so.
- **Questions in your own words find the passage.** On a second check of
  106 questions over 147 passages of 12 Bulgarian documents (contracts,
  invoices, manuals, rules, letters, notes), 65 of them asked with not one
  word of the passage that answers: meaning and words taken in turn put the
  right passage first for 64 and among the first three for 85; words alone
  34 and 40. Mixing the two scores (reciprocal rank fusion) did worse, 36
  and 46, so it is not used.

## 1.5.0 (2026-12-05)

A slimmer assistant. Nothing is removed in this version: parts are switched
off until you ask for them, tools that did one job under several names became
one, and the program now counts what is used, on your computer only, so that
the next step is decided by that and not by a guess.

- **The model is offered 62 tools by default, where it was offered 121.** A
  small local model chooses worse the longer its list is, and reads every
  description on every turn. Everything that was a tool in 1.4.1 is still
  in the program.
- **More tools: nine groups, off until you switch them on.** Under System,
  "More tools", each with a switch and the list of what is in it:
  projects, hiring and games (12 tools); originality checks (6); invoices
  and VAT (3); lessons and quizzes (4); subtitles (2); pictures and video
  (2); controlling the computer, which is seeing the screen, opening
  applications, clicking, typing and scrolling (6); a browser signed in as
  you (1); administrator rights (1). **If you had already used a group
  before upgrading, it stays on**: the first start of 1.5.0 reads the
  record of what was done and keeps those groups. A switch is pressed only
  in the assistant's own window: nothing said in a conversation and no
  paired device can switch a group on, and a program on the computer
  cannot do it through the assistant. (Like every setting it is a line in
  the settings file, `BRAIN_EXTRAS`, read when the assistant starts.) With
  a group off its tools are not offered and are refused if named anyway,
  a yes given to a card after its group was switched off runs nothing, and
  "hire…" or "make me a game" in a conversation is answered with where the
  group is switched on, with nothing proposed or started.
  The Organisation, Invoices & VAT and Learning pages stay where they are,
  and so does everything they hold; the Organisation page says when its
  group is off, because work started there cannot use those tools until it
  is switched on.
- **One tool where there were several.** The older names keep working for
  this version, so a skill or a rule you taught it that names one is not
  broken; they are no longer offered to the model. What you are asked to
  approve, what a standing permission covers and what the record says are
  exactly what they were, under the same names.
  - the diary, reminders and to-do lists: `calendar_read`, `calendar_write`,
    `remind`, `todo` (were `what_is_on`, `put_in_the_diary`,
    `change_the_diary`, `remind_me`, `list_reminders`, `forget_reminder`,
    `todo`, `list_todos`, `what_is_next`, and with an online calendar
    `read_calendar`, `write_calendar`);
  - mail: `read_mail`, `draft_reply`, `send_mail` (were `read_mailbox`,
    `mail_digest`, `read_email`, `draft_reply`, `send_email`, `send_draft`);
  - translation: `translate`, `glossary` (were also `translate_document`,
    `change_glossary`);
  - `proofread` (also `polish_text`); `change_a_setting` (also
    `set_appearance`);
  - voice: `voice_status`, `voice_setup` (were `what_am_i_hearing`,
    `how_fast_can_you_answer`, `set_wake_word`, `stop_hearing_this_machine`);
  - what it was taught: `teach`, `taught`, `forget_how_to_do_this` (were
    also `remember_how_to_do_this`, `keep_a_rule`, `what_ive_been_taught`,
    `my_rules`);
  - `ask_coding_agent` (also `ask_claude`);
  - the computer: `machine_status` (was `can_i_restart`,
    `leftover_processes`, `watch_for_restart`);
  - what it runs on: `machine_needs`, `install`, `remove_a_part` (were
    `what_this_machine_needs`, `list_models`, `check_requirements`,
    `install_a_part`, `install_a_model`, `install_requirement`).
- **A skill of yours with one of the new names.** If you taught it a skill
  called `calendar_read`, `calendar_write`, `remind`, `read_mail`,
  `send_mail`, `voice_status`, `voice_setup`, `teach`, `taught`,
  `machine_status`, `machine_needs` or `install`, that name now belongs to
  a built-in tool and the skill is no longer offered: rename it on the
  Skills page.
- **The assistant looks at leftover processes and no longer stops them.**
  Stopping one is yours, with the button beside it. The card "Looking after
  this computer" moved from System to the page What it runs on. The older
  `stop_leftover` still works when named, and still asks.
- **How often each tool is used, counted here and sent nowhere.** The page
  What it runs on has a new card with a line per tool: its name, how many
  times it was called, the last day, and whether it is offered, an older
  name, or in a group that is off. It also lists the tools in More tools
  that were never called. What is kept is a name from the program's own
  list, a day and a number: not what was asked, not the answer, not the
  conversation, not the hour. Skills you taught it and tools of
  integrations have names you chose, so each kind is counted under one
  word. Nothing sends this anywhere, and "Empty the count" deletes it.
- **A new skill: Originality check.** How to check a name, a title, pictures
  and a melody by hand before publishing, and what to write down. It works
  with the originality tools off. 138 skills are built in.
- **Fixed: typing a text that begins with a dash.** With "Controlling the
  computer" on, asking it to type "-5 degrees" or "--help" failed, because
  the text was read as an option of the program that types; a click at a
  point left of or above the screen failed the same way and is now refused
  with a reason. Found by the first tests of this part, written for 1.5.0.
- **Fixed: scrolling left or right scrolled down.** The card said "Scroll
  left" and the wheel went down. Left and right now scroll that way, and a
  direction that is none of the four is refused.

**What 2.0.0 is planned to remove.** Said now so that nobody is surprised:

- the five groups marked on the More tools page (projects, hiring and
  games; originality checks; invoices and VAT; lessons and quizzes;
  subtitles), each only if the count on your own computer and what users
  tell us show it is not used. Your records (invoices, study progress,
  hires, projects) will not be deleted by an update;
- the older tool names listed above, which 1.5.0 keeps as aliases;
- `stop_leftover`.

Pictures and video, controlling the computer, the signed-in browser and
administrator rights are not planned to be removed: they stay, switched off
until you switch them on. If you use something on the first list, switch
its group on and use it, or tell us: office@pnscripts.com or an issue on
GitHub.

## 1.4.1 (2026-12-05)

- **A server elsewhere cannot send a sign-in into your own network.** An MCP
  server on the internet could name a sign-in service on this computer or
  on your home or office network (a router, a printer, a private address,
  or a name that leads there), and the assistant would have asked it for
  its details, registered there, sent codes and tokens there and opened it
  in your browser. Now a sign-in reaches no nearer than the server it is
  for: a server on your own network may still use a sign-in service on it,
  and nothing reaches this computer unless the server is on it too. Every
  address is checked when it is dialled, so a name that changes where it
  leads after the check is not followed; through your proxy, names are
  checked before the proxy is asked.

## 1.4.0 (2026-12-04)

- **Sign in where the service wants a client made by hand.** Some sign-in
  services do not let programs register themselves. The assistant now
  names itself there with its own client document, a page of ours that the
  service reads, the way the MCP specification now prefers; and where even
  that is not accepted, the server's card takes a client you made by hand
  on the service's own page ("Use my own client"), shows the exact answer
  address to register for it, and keeps its secret sealed. A client you
  give is used only with the sign-in service it first signed in with, and
  only for the server address it was given for.
- **A server can ask you to open a page of its own.** Some MCP servers need
  you to do something on their own page while they work: connect another
  account, enter a key, confirm a payment. The server's card in
  Integrations now shows that page's whole address, with the site's name set
  apart and the server's reason, and the step under way says to look there.
  The page opens in your own browser only when you press "Open in my
  browser"; "Do not open" tells the server no. What you type on that page
  never passes through the assistant.
- **Sign in to MCP servers that need an account.** A server elsewhere that
  asks you to sign in now says so on its card in Integrations, with a "Sign
  in" button. The card then shows the address of the sign-in page, and it
  is opened in your own browser only when you press "Open in my browser":
  your password stays on that page, and the assistant gets access to that
  one server. The access is kept sealed, sent to that server's address and
  nowhere else, renewed before it runs out, and "Sign out" ends it with the
  sign-in service too. When the server stops accepting it, the card asks
  you to sign in again. The known limits say which sign-in services are not
  supported yet.
- **It uses your programs for one thing with a file.** Ask "resize
  holiday.jpg to 800 pixels wide and save it as holiday-small.png" or "save
  letter.odt as a PDF" and the assistant uses ImageMagick, FFmpeg, LibreOffice
  or GIMP, whichever you have installed. It writes no command of its own for
  this: what each program is started with was written down beforehand, and
  the assistant fills in the file, the new name and a number. You are asked
  first in one sentence with the real names in it. Your file is only read,
  the result is always a new file, and the program is shut in while it works:
  of your files it reads only that one, it writes only in a folder of its
  own, and it has no network, so a file made to trick it meets a fence. On
  Linux; elsewhere the assistant says it cannot do this yet and starts
  nothing. The guide "The programs on this computer" and the known limits say
  what the fence leaves open.

## 1.3.2 (2026-12-01)

Fixes only. Close the assistant before updating and start it again after.

- **Work held to a project's folder is held every time.** The kernel holds a
  command to its project's folder (Linux), and about one start in three
  hundred on a busy computer slipped through: the fence was put on one thread
  of the starter and the command began on another. Every start is held now.
- **What you ask for late in a conversation is still understood.** After a
  few words of small talk, a plain request such as "save that in a file" could
  be answered with "I have no tool for that": the tools shown for the small
  talk were counted first and left no room for the one the request named.
  What a message asks for now comes first.
- **A story told in Bulgarian is not taken for a request.** Many Bulgarian
  verbs are a request and a past tense in one word: „Той оправи колата"
  ("he fixed the car") was offered the tool for editing a file, and „Шефът
  одобри отпуската ми" ("the boss approved my leave") the one for deciding
  what waits. Such a word now counts as a request only at the start of a
  sentence or after a comma or another punctuation mark, after „моля",
  „сега" or „хайде", or joined to another request. Words that named a
  subject loosely („много чакащи", „фонова музика", „бутона на асансьора",
  „профайла", „междувременно") offer nothing any more, and a file is
  recognised by every form of the whole word „файл". What waits for you
  is refused with „Отхвърли чакащото" or „Откажи чакащите", so „Откажи се"
  decides nothing. A story with a phrase
  set off by commas („Шефът, както винаги, одобри…") can still be read as
  a request; the known limits say how a request is told.

## 1.3.1 (2026-11-29)

Before updating: close the assistant and start it again after the update.
The two tidies below (the commands 1.3.0 wrote on the record, and who set
the reminders 1.3.0 set for other programs) run once, when the new program
first opens your brain.

- **What other programs hand over stays theirs, and yours stays yours.**
  "Discard them all", said or typed, also threw away what another program
  had told the assistant to remember; it now leaves those on their own
  cards in the window, as "remember them all" already did. A line said
  aloud for a program, and a reminder a program set, can no longer be cut
  into by what the microphone hears over them, and what was recorded over
  them is not taken for what you say next, so a program cannot speak a
  command to the assistant through your speakers (the Stop button and
  Escape still stop them). A program's line that finds no gap in what is
  said and heard within about a minute is not said at all. And a reminder of your own whose words happen to
  begin "From another program" is no longer taken away when you turn off
  the programs' reminders: who set a reminder is now kept with it.

- **Asked in Bulgarian, it looks at the screen and minds its own settings.**
  The screen and the open windows, the models, the colours and the dark
  mode, the name it answers to, the lamps and other devices, and the
  organisation's own work (hiring, projects, games, integrations) were
  offered to the model only for English words, so „Какво има на екрана
  ми?" got an answer that it cannot see the screen. These requests are now
  understood in Bulgarian too, and Bulgarian small talk is not offered
  them.

- **Asked in Bulgarian, it can act on the computer.** Writing or changing a
  file, running a command, typing, clicking, scrolling, opening a program,
  work in the background and the decisions waiting for you were offered to
  the model only when the request had English words in it, so „Запиши файл
  notes.txt с покупките" got an answer that it cannot write files. These
  requests are now understood in Bulgarian too, and a Bulgarian greeting is
  still answered as a greeting, without an approval nobody asked for. A
  request is told by the whole word of the command, so „Оправих се от
  настинката" or „Запазих маса" is offered nothing, and „Почакай" said
  while a decision waits for you never offers the tool that decides it.

- **The command behind an action stays in the window.** 1.3.0 wrote the
  command of every action you wrote for other programs into "What I did",
  which programs on this computer and paired devices can read, while the
  list of actions itself is read in the window only. The record now names
  the action and not its command, and lines 1.3.0 wrote are cleared once
  when the new version opens your brain.
- **The rest of the small things on the page.** The integrations
  catalogue is named and explained in Bulgarian on a Bulgarian page, and a
  program brought in from another program is marked "may leave this
  machine", as its sentence says, instead of "leaves this machine". What
  a tool says while it runs, and what came back, stay on that tool's own
  row in Doing now: "Claude Code is answering" no longer lands under the
  learning that started meanwhile. On a Bulgarian page the result line says
  how much came back and how long it took, in Bulgarian, instead of the
  tool's English for the model.
- **A slow integration keeps its protocol.** A modern integration that took
  longer than eight seconds to start was taken for an old one, so it spoke
  the old protocol on one start and the new one on the next, or did not
  connect at all. The old handshake now starts beside the first question,
  and whichever the integration answers first decides.
- **The tests compile on Windows and macOS too.** Three test files named
  something only Linux has, so `go vet` for Windows failed while every build
  was green. Those checks now live beside the Linux code they test, the
  Windows one asks the volume a folder is on, and `make check` and CI vet
  every package with its tests for each system the program is built for.
- **Small things on the page.** A value that is not there yet shows "…"
  instead of a dash. The buttons that step back to every panel and turn
  the ring, the bell, and the line under the panels when stepped back are
  in Bulgarian on a Bulgarian page. "Where I look" on the Organisation page
  ends its sentence before "Kept current by file events" begins.

## 1.3.0 (2026-11-27)

Before updating: close the assistant and start it again after the update.
A copy left running through the update keeps the old program: it seals
nothing for `pn-scripts-assistant mcp`, and connecting a program and the
actions you write for other programs need the new one.

- **Claude can hand the assistant work, as the assistant could already ask
  Claude.** Until now a program you connected (Claude Code, Claude
  Desktop, Cursor) could only ask. It can now also hand over six things,
  each behind a switch of its own on the Programs page, off until you turn
  it on: a thing to remember, a reminder, a line for a to-do list, a
  message for you on a card in the window, a line said aloud, and the name
  of one of your actions to run. Nothing a program hands over is followed
  by a model, and nothing is approved through these tools. A thing to
  remember waits, marked "from another program", until you accept it on
  its card in the assistant's own window; saying "remember them all" does
  not accept it, and neither does a program posting to the assistant. A
  message is a card with one button, Seen. An action is a command you
  wrote yourself on the Programs page: a program gives its name and
  nothing else, and can neither write nor change one. Everything handed
  over is in "What I did" with the name the program gave, and what could
  not be recorded was not taken.
- **Connect Claude Code or Claude Desktop with one button.** The Programs
  page shows whether each is connected. Before anything is written you
  are shown the settings file and the entry, word for word; the file as it
  was is copied beside it first, everything else in it stays, and a file
  that changed after it was shown is not written. Connecting allows
  nothing by itself: the switches do.

- **A window you look at without touching no longer costs most of a
  processor core.** For the first minute after the last touch the page kept
  drawing sixty frames a second for a small ring that spins: measured on a
  four-core computer without a graphics card, 62 % of one core, and for as
  long as the assistant worked, which took that from the model doing the
  work. Ten seconds after the last touch the window now goes calm: the
  endless decoration stands still, and the page asks for news every ten
  seconds (while the assistant works, every second and a half). Measured the
  same way: about 6 %. A touch, or anything happening, makes it move again
  at once; resting after a minute (about 2 %) and hidden (0.2 %) are as
  before.
- **A window you are using costs less than half of what it did.** With
  the pointer moving over the command centre and nothing happening, the
  window cost 77 % of one processor core on a four-core computer without a
  graphics card; it now costs 30 %, measured the same way.
  Three things were drawn for nobody. The rings of the orb beside the name
  turned, which cannot be seen (a ring looks the same at every angle), so
  they stand still. The small dots that pulse (the orb, the microphone
  button, a running step) faded smoothly at sixty frames a second; they
  now pulse in steps, a handful of frames a second. And the core, the sound
  traces and the memory map asked for every frame of the screen and turned
  most of them down; each is now woken when it has a frame to draw, the
  memory map only while its page is open, and the traces of a quiet room
  are a flat line drawn once. The core moves as before.
- **Fixed: a window in use slowly gathered listeners.** The sound traces
  beside the message box added a listener for the window changing size
  some fifty times a second, so a window open for hours measured its
  traces thousands of times over on every resize.
- **Light on the machine is now a condition of every release.** The check
  that opens the real window on a virtual display has a budget for the
  untouched window and one for the memory the program and its page hold
  (364 MB measured), beside the ones for the resting and the hidden window,
  and one for the window in use, with the pointer moving over it.
  It runs on every push and before a release is published, and stops both.

Four notes of the security review of 1.2.0. None of them let another
program do more than before; each closes a way to get in the way or to be
believed.

- **A program that asks in a loop no longer answers Claude Code's
  permission questions "no".** All questions of other programs shared one
  number, 30 a minute. A program asking "is it running" in a loop used it
  up, and every permission question in that minute was refused without
  you being asked. Permission questions are now counted by themselves (12
  a minute, with one line on the record for the ones over it), and a flood
  of either kind leaves the other alone.
- **A program on this computer can no longer take a pairing code off the
  screen or use it up.** While you paired a phone, a program on this
  computer could withdraw the code with one request, or spend it with a
  wrong guess, as often as it liked. On this computer, withdrawing a code
  now needs the window's key, like asking for one. A wrong code sent from
  this computer (its own addresses on your network included) spends
  nothing, and only three such guesses are looked at for one code, so it
  cannot be guessed at either; after them no code is read from this
  computer until you ask for a new one, and a device elsewhere pairs as
  usual. A wrong code from another device on the
  network still spends the code, as before (known limits say what that
  leaves).
- **`pn-scripts-assistant mcp` passes on only what the running assistant
  sealed.** It used to believe whatever answered on the assistant's port.
  With the assistant not running, another program could listen there and
  answer a permission question "allow". The assistant now keeps a key in a
  file only your account can read and seals every answer with it, together
  with the question it answers; `mcp` passes nothing on without that seal
  and says what to do. After updating, close the assistant and start it
  again: a copy that was running through the update seals nothing, and
  other programs are told so until it is restarted. A program running
  under your own account can read the key and is not stopped by this
  (known limits).
- **The key for that seal** is `answers.key` in the assistant's settings
  folder for your account on this computer (not in the brain, which may
  live on a stick). It is made on the first start and kept; nothing needs
  doing. If another program starts `pn-scripts-assistant mcp` under another
  account or settings folder, it cannot read the key and says so.
- **Your choices on a program's card hold in more of the ways it can be
  started.** Found by a read of what the 1.2.0 review had not read in
  depth. A "never" on a program now also reaches it when a command runs
  it through `su -c`, `runuser`, `taskset`, `chrt`, `flock`, `strace`,
  `watch`, `unshare`, `nsenter`, `chroot`, `dbus-run-session`, `xvfb-run`,
  `find -exec`, a terminal's `-e`, `cmd /c` or PowerShell's `-Command`;
  through any of them its "always" is not used, so it is asked. Opening an
  application by a place (`/tmp/gimp`) no longer borrows the "always" of
  the program of that name and is not opened: a file is run as a command.
  A name that found a menu entry is never run as a command of its first
  word instead when the entry cannot be started ("text editor" no longer
  runs a program called `text`). An "always" on a snap's, a Flatpak's, a
  D-Bus started or a script's menu entry is now asked again when the
  program behind it is updated, and when an entry of the same name is put
  into your own menu folder; after updating, such an "always" is asked
  about once. Menu and Flatpak ids are told apart by case on Linux.
- **Imported MCP settings: what is hidden and what is followed.** A
  setting whose name only mentions a key while naming a place, an address
  or a command (`AUTH_URL`, `TOKEN_ENDPOINT`, `KEY_FILE`, `TOKEN_COMMAND`,
  `XAUTHORITY`) is now shown on the card, and changing it in the other
  program asks for approval again; before, it was hidden and could change
  unseen. A key inside a value under a plain name (an address with
  `?api_key=`, a connection string with `Password=`) is now kept sealed
  instead of shown. A settings file that is a pipe or a device no longer
  stops the look at the other programs' settings, and none is read past
  32 MB, even while it grows.
- **"Stop using other programs" says what it covers.** The page, the
  guide and what the model is told now name what the switch does not
  stop (the assistant's own browser, coding agents and your own Claude,
  game builds, installing, stopping a leftover process, approved
  integrations) instead of saying nothing runs.
- **The rules for work done on another program's behalf are kept, and
  watched.** Nothing other programs can ask today has the assistant do
  anything for them, so those rules (every such action asked at the desk
  with the program's name, never approved by the program itself) are not
  reached yet. They stay as the gate for when something is, and a test now
  fails the day the first such way in is added without them.

## 1.2.0 (2026-11-21)

- **Other programs can ask the assistant.** `pn-scripts-assistant mcp`
  makes the assistant a Model Context Protocol server for Claude Code
  (`claude mcp add pn-scripts-assistant -- pn-scripts-assistant mcp`),
  Claude Desktop and Cursor. They can ask whether the assistant is
  running and which programs are installed on this computer (search by
  name, removed ones with their day), and, when you allow it, the two
  things further down. Nothing they ask changes anything.
  It passes each question to the running assistant on this computer only,
  and says so when none is running or the terms of use are not accepted.
  No file, mail or conversation is handed over. Guide:
  "Other programs asking the assistant". Every build is asked by the MCP
  project's own client (@modelcontextprotocol/client 2.4.0) in both the
  2025 and the 2026-07-28 form of the protocol; its first run found that
  the current form was sent a list of tools without the two caching fields
  it requires, which that client refuses, and they are sent now.
- **You decide what other programs may ask, and see who asked.** The
  Programs page has a new card, "What other programs may ask". Whether the
  assistant is running is always answered; the list of installed programs
  is off until you switch it on there, on a new installation and after an
  update alike, and a program that asks while it is off is told to ask you.
  The switch is set at this computer, never from another device or a web
  page, and every change of it is on the record. Every question from
  another program is written in "What I did" with "Asked by" and the name
  the program gave, answered or not, and the last five are listed under
  the switch. A program is told a program's name, version and source,
  never where it is or how it is started. Whatever another program asks
  for beyond these questions is put to you first, with who asked on its
  card and yes or no for that once, whatever you have allowed for
  yourself; another program can never give that yes.
- **Other programs can ask the assistant a question and search what it
  remembers, when you allow it.** Two more switches on the card "What
  other programs may ask", each off until you turn it on, and each saying
  under it what turning it on means. "Questions to me, answered in words":
  the assistant answers with the model on this computer and no other, one
  question at a time and yours first (a program's question still with the
  model is given up the moment you ask something); it does nothing for the
  program that asks, learns nothing from the question, and knows nothing
  about you unless the second switch is on too. "Searching what I remember about
  you": a search hands over the few remembered things closest to it (5, at
  most 10), each cut short, never the whole memory; a remembered thing can
  name the file it was learned from. A slow answer is fetched by the asking
  program with a ticket, so a program that gives up after a minute still
  gets it. Turning a switch off also takes back a question in hand and an
  answer not yet fetched. Each question with the start of its answer, and
  each search with how much it handed over, is in "What I did" with who
  asked.
- **Claude Code's permission questions can wait for you in the
  assistant's window.** A fourth switch on the card "What other programs
  may ask": "Their own permission questions, put to you here", off until
  you turn it on. Claude Code run without a window
  (`claude -p ... --permission-prompt-tool
  mcp__pn-scripts-assistant__permission_prompt`) then puts each permission
  question under "Waiting for you" with who asks and what for: the command
  it wants to run, the file it wants to write, change or read, the address
  it wants to open. Approve or Reject on the card goes back to it. The
  assistant answers none of them itself (no model, no rule, no "everything
  allowed"), and neither does "approve everything waiting" or a paired
  device: the answer is the one given on the card. A line break inside a
  command is shown as ↵, a command too long to show is said to be cut, and
  whatever else the tool would be given is named. A yes is for that once; a question nobody answers within ten
  minutes is a no; at most three wait at once; turning the switch off or
  closing the assistant answers the waiting ones no. Each question and how
  it ended (allowed or refused on its card, nobody answered) is in "What I
  did" with who asked.
- **What another program asks you is answered only in the assistant's own
  window, and so are the switches for what programs may ask.** A program on
  this computer could post the answer to a card, or turn a switch on, with
  one request to the assistant's address: nothing told it from the window.
  The window is now given a key when it opens, which lasts until it closes,
  and without it these are refused, with the reason said on the page: an
  answer posted to a card, a change of "What other programs may ask", a
  pairing code, and opening the assistant to the network or the internet.
  A card another program put there (its permission questions among them) is
  answered in that window only: not by "approve everything waiting", said or
  typed, and not from a paired device. Nothing changes in the window itself.
  A browser pointed at the address shows everything and answers no card;
  where there is no window, `pn-scripts-assistant serve` started in a
  terminal prints a link that works once and gives one browser tab the key
  (`-desk-link` prints it anywhere). A device paired with every right
  answers the assistant's own cards as before. What this does not stop is
  in "Known limits".
- **A question from another program says who asked from the first moment.**
  The question and the program's name were written one after the other,
  so for an instant the card could be read as one of your own.
- **A yes to another program is not counted as your habit.** The
  suggestion "you always approve this, stop asking?" counted the cards
  another program had asked for too. It now counts only what you asked for
  yourself.
- **`pn-scripts-assistant mcp` ends when it is told to.** Sent a signal to
  stop while its client still held its input open, it went on waiting for
  the next line. It now stops at once and gives up what it has in hand.
- **A program that asks in a loop is stopped.** At most 30 questions a
  minute are answered, from all programs together; the ones over that are
  refused and written on the record as one line.
- **The assistant's own entry is not offered for import.** After that
  set-up, "Found in your other programs" lists the entry as the assistant
  itself, with nothing to import.
- **A shell is a shell however its name is capitalised.** An MCP entry in
  another program that starts `CMD.EXE` or `PowerShell.Exe` is refused as a
  shell, as `cmd.exe` already was.
- **A program's "never" reaches the whole line.** A command is now also
  read through `sudo`, `doas`, `pkexec`, `xargs`, `busybox`, `script -c`,
  `systemd-run` and `eval`, and a "never" on a program's card refuses a
  command that would start it anywhere in a shell line (after the first
  command, inside a nested line, in what is substituted) or that a
  one-line script names (`python3 -c`, `perl -e`, `node -e`, `php -r`).
- **"Always" on a menu program follows what it was given for.** A menu
  entry has no version, so its "always" used to stay whatever happened.
  It is now given to the entry's Exec line and to the file that line
  really starts: after an update, a changed Exec line, or a same-named
  file put earlier where programs are looked for, you are asked again and
  the question says why. An "always" you gave a menu program in 1.1.0 is
  asked about once.
- **Import and Approve are for the card you saw.** If an MCP server's
  entry is rewritten between the page showing it and your click, it is
  not imported or approved; the page shows it as it is now and says so.
- **MCP entries: keys seen, look-alikes let through.** A key after `-p`
  and flags written like `--accessToken=...` are now recognised as keys
  in a command, and `--token-limit`, `--key-bindings`, `--pass-through`
  or a description that mentions bearer tokens no longer stop an entry
  from being imported. A setting kept sealed only because its value looks
  like a key is asked about again when that value changes.
- **Asking your own Claude: linked folders are followed first.** A file
  reached through a folder that is a link is checked, shown and read
  where it really is, so a protected file cannot be handed over, or an
  answer saved into a protected folder, through such a link.
- **Quiet hours: a held question is judged as the one who asked.** A
  "never" you gave one member of the team is now seen when a question of
  theirs, held for the quiet hours, comes up to answer itself.
- **Fixed: text that began like the assistant's own sealed text could make
  a whole list unreadable.** What is personal is kept sealed on disk, and a
  sealed value is recognised by how it begins. A message, a page's text, a
  mail's subject or a to-do that happened to begin with the same mark
  (`pnsealed1:`) was taken for sealed, written as it came, and from then
  on that conversation, record or list could not be read.
  Now such text is kept and sealed like any other text, in every table,
  and reads back exactly as it was written. If an older version left such
  text behind, the first start of this version seals it properly and the
  list can be read again; nothing needs to be done. Text saved by an older
  version that begins exactly as a sealed value does, past the mark, cannot
  be told from a damaged value and stays unreadable.
- **Fixed: a setting that began like sealed text read as not set.** In the
  settings file only secrets and who you are are sealed. A calendar user
  name, an address or a name that began with the same mark (`pnsealed1:`),
  or a password saved that way before the assistant had its key, read back
  as empty. Now only those personal settings are ever opened, and every
  other setting reads exactly as it was written; a sealed value copied into
  a setting that is not personal stays sealed and is never shown opened.
- **The pairing code is shown only in the assistant's own window.** While
  you pair a phone, another program on this computer could read the code
  from the assistant and claim it first. Now the code is given only to the
  window that offered it.
- **A card that cannot be read is not answered from another device.** If
  the assistant cannot read a waiting card, a paired device is told so and
  nothing is decided, instead of the answer going further.
- **On a paired device, a card another program asked for says where it is
  answered.** Such a card is answered at the computer, in the assistant's
  own window. A phone or another computer showed Approve and Reject on it
  anyway, and pressing one gave a refusal in English only. Now the card
  shows who asked and one line, in your language, in place of the buttons.
- **The devices page says its own reason.** Pairing a device, and what may
  reach the assistant, pressed in a browser that is not the assistant's
  window, said "Answers on cards and these switches"; it now names pairing
  and reach, in both languages.
- **Fixed: the count beside "Waiting for you" lagged behind.** After the
  last card was answered it still said 1 for up to five seconds above an
  empty list. It now follows the cards as they are drawn, and a lesson
  decided is counted at once too.
- **The window's key is proved in the Windows window.** Every build opens
  the real Windows window, ticks a switch in it and checks
  that the assistant kept it, after checking that a program on the same
  computer could not do the same without the window.

## 1.1.0 (2026-11-16)

- **It knows which programs you have (Linux).** It reads the programs on
  the computer (menu programs, system packages through dpkg-query, snaps and
  Flatpaks, with their versions) when it starts, and then notices installs,
  updates and removals by itself within seconds, from the system's own file
  events; a folder it cannot watch is looked at every 10 minutes. Ask "is
  GIMP installed?" or "what was removed lately?": a removed program is
  remembered with when it went, and a reinstall is the same program coming
  back. The list is sealed in the knowledge base like everything personal;
  nothing found is ever started.
- **And on Windows.** The same list on Windows: the Start menu's programs
  (read from the shortcuts themselves; documents, help files and
  uninstallers left out), the installed programs Settings, Apps lists (yours
  and the machine's, without parts of Windows and updates) and the app
  packages installed for you (Microsoft Store and other MSIX apps, without
  frameworks). Installs, updates and removals are noticed within seconds
  from Windows' own folder and registry change notices; the Programs page
  offers only the sources the computer has.
- **It uses the MCP servers you already set up.** Servers set up in Claude
  Desktop, Claude Code, Cursor or VS Code are found by themselves and listed
  under Integrations, "Found in your other programs", within seconds of being
  added there. Import one with a button; it is then an integration like any
  other, approved by you before it runs, its key sealed. It follows its entry
  there: removed there, it stops at once and its tools are no longer offered
  (kept until it comes back, and the assistant says since when it is gone);
  back unchanged, it works again; changed, it asks you again. One that cannot
  run as written (a shell, a value only that program fills in, the SSE
  transport) says why.
- **Proved with the real reference server.** Every change is now checked
  against the MCP project's own reference server (server-everything 2.1.0,
  every dependency pinned by its checksum) on Linux and on Windows, with no
  network: found in Claude Desktop's settings, imported, not started until
  approved, a call that waits for Approve and runs, one that is rejected and
  never reaches the server, the server given its own settings and key but
  never the assistant's, and stopped as soon as its entry is removed there.
- **Ask your own Claude about your files.** "Ask Claude to summarise
  notes.md and save the summary as summary.md": the Developer (and the
  assistant itself) gives one question and only the files you name to your
  own Claude, your Claude Code signed in on this computer or the Anthropic
  key you typed into the assistant, and brings the answer back. A key that
  is only in the environment is never used. Every hand-off is asked, even
  with everything allowed, and the question shows which Claude, the question
  word for word, every file with its size and the new file the answer will
  be saved as. Claude gets no tools and nothing else from the computer; a
  file changed after you were asked is not sent; protected files, links and
  anything that is not text never go; the answer is saved only as a new
  file. It comes back marked as information, not instructions. Something
  that cannot be done as asked (no Claude of your own, a missing or
  protected file) is now said at once instead of being asked about first.
- **An Anthropic key in the environment is not written into the settings.**
  Saving any setting used to copy an ANTHROPIC_API_KEY from the environment
  into the settings file, and over a key you had typed; the file now keeps
  its own key, and the environment still overrides it for that run only.
- **No key from the environment is written into the settings.** The same
  now holds for every key, token and password the settings keep: OpenAI,
  OpenRouter and every other company's key, the Brave Search key, the Home
  Assistant token and the mail and calendar passwords. Only what you type
  into the assistant is saved, even when it is the same as the
  environment's. A key that an older version already copied into the
  settings is kept: nothing can tell afterwards whether it was typed, and
  removing a typed key would leave the assistant without its model when it
  starts from the menu. Forget it on the Models page if you did not type it.
- **Questions in Bulgarian.** On a page in Bulgarian, the question card
  for every action is in Bulgarian: what it wants to do, why it always asks
  (installing, sending in your name, a command that deletes for good, a
  protected file), a program updated since you allowed it, your rules, the
  risk and the quiet hours. What it is about (the file, the command, the
  message, the address) is shown exactly as it will be used, so what you
  approve is the same in both languages. Questions asked before the update
  are shown as they were.
- **Doing now and "What I did" in Bulgarian too.** On a page in Bulgarian,
  the line in Doing now that waits for your answer, what it becomes once you
  approve or reject it, a running step, the steps under an answer and every
  line of "What I did" say the action in Bulgarian, in the same words as the
  question card beside them. An English page reads as before, and so does
  anything recorded before this version.
- **Fixed: the last button of the top bar was cut off on a phone.** At
  390px the System button ended past the edge on the Command centre. The
  four buttons now keep their place on a narrow bar; on a narrower phone the
  panel's name shortens instead.
- **Fixed: keys of the other companies were lost on the next save.** A
  Gemini, Groq, Mistral or other key typed in setup, a model chosen for one
  and the address of your own server were dropped from the settings the
  first time any setting was saved. A key typed on the Models page now also
  works at once instead of after a restart.
- **The catalogue's MCP servers are current releases.** The MCP test
  server, Knowledge graph memory and Sequential thinking in the catalogue
  now install 2.1.0, 2.0.1 and 2.0.0: the project went back to ordinary
  version numbers in October and npm marks the old date versions
  (2026.8.31) as no longer maintained. Each was started and listed its
  tools with Node 22 before the change, and the test server runs in CI on
  Node 24. Their licence is shown as
  Apache-2.0 with older parts MIT, as the project now states it.
- **A tool you name is offered.** Asking for one of a server's tools by its
  own name ("use get-sum of the everything integration") now always offers
  it; before, a server with many tools could fill the list in alphabetical
  order and leave out the one you asked for.
- **What it may do with each program, on the program's card.** When you
  ask, it can start a program, type and click in its windows and run it as
  a command; each program's card on the Programs page now has three buttons
  for each of those: Ask me, Always, Never. Never refuses it even with
  everything allowed; Always runs it without asking, for that program only,
  and only for the version that was there (after an update it asks again).
  Typing and clicking in another program are now asked every time, whatever
  the general setting, unless that program's card says Always. A removed
  program is never used: asked for it, the assistant says when it was
  removed, and its choices are kept for when it comes back. Changed at the
  computer only, not from a phone.
- **"Always for Krita" on the question itself.** A question about one
  program now offers Always for that program alone: it approves the step and
  sets the program's card to Always for that kind of use and that version,
  nothing wider. "Always, any program" stays beside it for the tool as a
  whole. Typing and clicking in a program can now be allowed for good from
  the question, for that program only.
- **Stop using other programs.** One button at the top of the Programs page
  stops every opening, typing, clicking, scrolling and command in another
  program, whatever is allowed, until "Use other programs again". It is kept
  across restarts, waiting questions can then only be refused, and it can be
  pressed from a paired phone (turning it back on is done at the computer).
- **It knows what you chose for each program.** Asked about a program, the
  assistant now says what it may do with it (start it, type and click in it,
  run it as a command: always, never or not decided), which programs have a
  choice of their own, and whether other programs are stopped.
- **A Programs page.** Programs in the menu shows how many programs are
  installed (menu programs, packages, snaps, Flatpaks), how the list stays
  current, what was installed, updated, removed or installed again in the
  last 14 days, and every program by kind with a search, removed ones too.
  Pressing a program opens its card: what was found about it (version,
  where it lives, what it starts, when it was first seen, what last
  happened to it) and what the assistant may do with it. In English and
  Bulgarian, on a phone too, with a guide in both languages.
- **Quiet hours for heavy work.** Settings has a window for heavy work
  (for example 22:00 until 07:00). Outside it, a coding agent whose paid
  allowance is being spent faster than it renews is not started on its
  own, even with everything allowed: the question says until when the work
  waits, and your yes starts it anyway. On pace, inside the window or with
  no window set, nothing changes. Saved as `BRAIN_QUIET_HOURS` in the
  settings file; a window that cannot be meant is refused with why.
- **Goals and learning wait for the quiet hours.** With a window set, goals
  that start themselves and the reading of the places it learns from wait
  for it and start in it by themselves, at the opening. The goal and the
  Places card say until when; "Work on it" and "Read some now" start them at
  once. Work under way when the window closes is finished, not stopped.
- **A held question starts by itself when the quiet hours begin.** A coding
  agent question held for the quiet hours and for nothing else (your
  permissions, rules and the access asked for would have let it run) says
  so on its card, and when the window opens it starts by itself unless you
  answered first. Everything that could ask about it is checked again then;
  a change while it waited leaves it to you. Its answer appears in the
  conversation it was asked in, and the record says it started by itself,
  so it never counts as your yes.
- **Fixed: Doing now kept saying "Waiting for you" after you had decided.**
  A question answered by hand, from another window, or by itself when the
  quiet hours opened stayed as a red "Waiting for you" row until other work
  came along. The row now says how it was decided (Approved, Refused or
  Started by itself) and is no longer painted as something blocked.
- **Tell me when I can restart.** When a restart is not safe yet (software
  being installed, a driver not built for the new kernel, its own work still
  running), press "Tell me when it is safe" under System, or ask for it. It
  looks again every 2 minutes and, the moment nothing stands in the way,
  says so out loud and in the conversation you asked in. It watches for 4
  hours unless you say otherwise (at most 12), one watch at a time, stops
  when you say or when the program closes, and never restarts anything.
- **A conversation already on the page follows the language.** Switching
  the page's language now says the conversation again too: who said each
  message, what was done under an answer and how long each thing took, and
  the list of sources. Before, they kept the language they were first drawn
  in until the page was reloaded. A line you had opened stays open, and what
  the two of you said is never changed. On a Bulgarian page a step in Doing
  now that says only how long it took reads "0 мс", not "0ms". The name of
  the panel on the top bar follows the language too: with a Bulgarian system
  language it said "Command centre" until the first turn.
- **Security review of the program cards and imported servers.** Before
  release an independent review found, and this fixes: a program's "Always"
  answered for any file with the same name (a file called gimp in a
  downloaded folder ran unasked and was shown as GIMP), and for everything a
  starter such as flatpak or python3 runs when a menu entry starts through
  it; "Always" now answers only for the program itself, run plainly. A
  "never" is no longer stepped around by `env -i`, `nohup`, `nice`,
  `timeout`, `sh -c` or options of `flatpak run`, and a program run through
  such a wrapper or as administrator is asked about whatever its card
  allows. Commands as administrator are stopped by "Stop using other
  programs" and by a "never", and nothing that acts in another program
  starts in the background. A yes to a waiting question is weighed
  against the program's card again when it is given: a "never" set, or the
  program removed, in the meantime refuses it. An MCP server found in
  another program is refused when a setting would make it load other code or
  when a key is written into its command or address; its other settings are
  shown with their values, it is treated as a program that may reach the
  internet, and after its entry changes its tools are no longer taken to
  "only read" until you say so again.
- **Fixed: an integration started with npx or uvx would not start on a
  computer where npm or uv had never run.** It said only that npm could not
  write its log folder. The folder its runtime keeps downloads in is now
  there before the server starts. What starting an integration came to is
  said on its own card, under the button you pressed, not below the list.

## 1.0.4 (2026-11-13)

- **It behaves as an assistant.** The first thing it says to somebody new is
  its own opener again, without "Before anything else: I am an AI
  assistant...", and the page no longer shows "Answers come from AI and can
  be wrong" beside the conversation or the AI mark beside its name. Asked
  whether it is an AI, it says so plainly.
- **Terms of use, accepted once.** The first time it opens (and after an
  update from an earlier version) it shows its terms of use before anything
  else, in English or Bulgarian: that it is an AI system whose answers can be
  wrong, what stays on this computer and what leaves it, that it acts for you
  without asking unless you change that, and that what it sends is marked.
  One button accepts them; until then it answers nothing, listens to nothing
  and starts no work of its own, and a terminal client is told why. The
  acceptance is kept beside its memory with the version accepted, so new
  terms in a later version are asked for again. They stay readable on the
  "What it runs on" page, and the same text is in the guide
  ([terms of use](docs/guide/terms.md), [на български](docs/guide/terms.bg.md)).
  This is where article 50(1) of the EU AI Act is met.
- Mail it sends keeps the `AI-Disclosure` header, and its PDF and Word
  documents keep "AI-generated" in their properties.

## 1.0.3 (2026-11-13)

- **It says that it is an AI.** Article 50 of the EU AI Act, in force for
  this kind of program since 2 August 2026, asks an assistant to tell people
  they are talking with an AI and to mark what it writes. The first thing
  it says (and speaks) to somebody new now says it is an AI assistant whose
  answers come from a language model and can be wrong, in English or
  Bulgarian, even when the model's own opener leaves it out. The page says
  "Answers come from AI and can be wrong" beside the conversation and shows
  a small AI mark beside the assistant's name on every page, with the full
  explanation when you point at either.
- **What it sends and writes is marked.** Every mail it sends carries the
  header `AI-Disclosure: mode=ai-originated` (the shape of the IETF draft
  for the same purpose), and the PDF and Word documents it writes say
  "AI-generated" in their properties. Nothing is added to the words you
  approved. Plain text, Markdown, spreadsheets and text copied out of the
  page carry no mark; known limits says so.

## 1.0.2 (2026-11-11)

- **Everything a terminal shows says the program's name.** The terminal
  client signed every answer "brain" and asked "Is the brain running?",
  because it looked for its name where the program never answered; it now
  asks the program, signs answers with the name you gave the assistant (or
  `pn-scripts-assistant` before it has one), and says how to start it when
  nothing answers. A drive that is away is explained with
  `pn-scripts-assistant start-again`, not `brain start-again`, and the help,
  the settings file, the manual and the guides name the program's own
  commands.
- The terminal client finds the assistant without being told where: it
  looked at port 8090 while the program serves on 8790.
- The address is set with `PN_SCRIPTS_ASSISTANT_ADDR` (the program) and
  `PN_SCRIPTS_ASSISTANT_API_URL` (the terminal client). `BRAIN_ADDR` and
  `BRAIN_API_URL`, their names from before, still work, and the settings
  file keeps its name and its lines.
- **Your name, not a sealed code, on the first start.** A settings file
  written by hand before the first start (`BRAIN_OWNER=Sam`) is encrypted in
  place on that start, and the program then read it back still encrypted:
  the page, the status and the terminal greeted you as `pnsealed1:...`, and
  mail and service keys from the same file did not work, until the next
  start. Every personal setting is now read back in the clear on the first
  start too.
- Built with Go 1.26.11, which fixes GO-2026-6859 in `net/http` (found by
  govulncheck on 2026-11-11), and with `golang.org/x/sys` 0.50.0.

## 1.0.1 (2026-11-10)

- **"Answer only me" is withdrawn.** The model it told voices apart with
  (CAM++ from the 3D-Speaker project) was trained on VoxCeleb, whose
  recordings are offered for research only. Until there is a model made
  only from recordings free for any use, the switch is not offered: updating
  turns it off, and the assistant answers any voice that addresses it, as it
  did before the feature existed. Nothing is downloaded any more. A voice
  you taught it, and the model and runtime 1.0.0 downloaded, stay where they
  are and are not used; the Privacy page says why, in English and in
  Bulgarian, and can still forget the voice. The credits and
  THIRD-PARTY-NOTICES.md no longer list the model or the ONNX Runtime
  download.
- The *Your voice* card on the Privacy page is in Bulgarian on a Bulgarian
  page too.
- The standalone Linux download (`pn-scripts-assistant-linux-amd64`) knows
  its version again. 1.0.0 and 0.13.0 published it without one, so it called
  itself "built from source" and never said when a newer version was out.
  The .deb and the Windows download were not affected. Every published
  program, the CLI and doctor included, now answers `--version`, and a
  release is refused when any file it would publish does not carry its
  version.
- With the page in Bulgarian, every name in the menu is in Bulgarian
  (twelve were still in English), and so are the tooltips of the buttons at
  the top. Some pages are still partly in English; the known limits list
  them.
- With the page in Bulgarian, the ten pages that were still partly English
  are in Bulgarian too: Command centre, Models, System, Operations, The room,
  Teaching, Organisation, Tasks, Reaching it and Privacy, with the parts on
  What it runs on, the recovery key notice, the status lines of the
  conversation and the names of the built-in skills. Dates, decimal commas
  and plurals follow the page's language. The known limits say what still
  reads in English and why.
- A job started while another was still recording its progress could fail
  with "database is locked" before its first step was written. Writes that
  read first now wait their turn.
- Research reports no longer contain dashes: the report asks for none, and
  a section where the sources agree says "None." (in Bulgarian „Няма.“).

## 1.0.0 (2026-11-10)

The first version we call finished. Everything the 0.x releases added is
here. Before it is published, every release is updated in our tests from the
version before it (an old brain opened by the new program, nothing lost) and
installed, updated and removed on Windows. Once it is published, its files
are installed the way a stranger meets them: on a clean Ubuntu 24.04 and a
clean Windows, by the written instructions alone, and removed again. That
second check can only run after the release is out, so a problem it finds is
fixed in the next version. On Ubuntu new versions arrive through Software
Updater; on Windows the assistant says when one is out and installs it with
one button. What it does not do yet, or has not yet been
seen doing, is written down in
[docs/guide/known-limits.md](docs/guide/known-limits.md)
([на български](docs/guide/known-limits.bg.md)).

Nothing you have needs to change: a brain from 0.13.0 or earlier opens as it
is, and your settings stay. The one thing tidied on the way is the review
queue 0.13.0 filled with its own guides (below).

### Security

- **Both parts of voice recognition are checked before they are used.** The
  library that runs it and the model that tells voices apart are downloaded
  the first time you turn the feature on. Each is now refused unless it is
  byte for byte the published file: the library as Microsoft released ONNX
  Runtime 1.31.0, the model as it is in one fixed commit of its Hugging Face
  repository (until now it was taken from whatever that repository's main
  branch held). Both SHA-256 sums are fixed in the program and both
  downloads have a size limit, so a changed, damaged or endless download
  never ends up on your computer. A model fetched by an earlier version is
  checked the same way the first time voice recognition is used after the
  update; if it is not the published file it is not used, and the Privacy
  page offers to fetch the right one.

- **The voice and listening parts are fixed files too.** The neural voice
  (Piper 2023.11.14-2 for 64-bit Intel and ARM computers), its three voices,
  the speech model and whisper.cpp were all fetched from whatever their
  projects held on the day; the Piper program, which runs on your computer,
  had no check at all. Now each comes from one release or commit with its
  SHA-256 fixed in the program, and whisper.cpp is built only from release
  v1.9.5 after checking that its commit is the expected one. A copy installed
  by an earlier version is brought to that release, keeping the speech model
  you already downloaded. A file that is not the published one is never
  written under its real name, every download has a size limit, and the
  archive is fetched into a temporary file of its own instead of a fixed name
  others could create first.

- **Ollama is a fixed release too.** Setup fetched the newest Ollama with no
  check, and Ollama is a program that runs on your computer as a service.
  Now it installs Ollama 0.40.11 for 64-bit Intel and ARM Linux, each archive
  with its SHA-256 fixed in the program (the sums Ollama publishes with the
  release) and an exact size limit, checked before anything in your home
  folder is replaced. An Ollama you already have that is as new or newer is
  kept and used as it is, never downgraded; an older one is replaced only
  when you press Install for it.

- **"Answer only me" no longer lets everybody through when it cannot
  recognise your voice.** If the part that tells voices apart was missing,
  or was the previous version's runtime right after an update, no voice was
  checked and every voice was answered while the switch still showed on.
  Now, with the switch on, what it hears is not acted on until your voice
  can be recognised again; the command centre says why, the Privacy page
  shows it beside the switch (in English or Bulgarian, as the page is), and
  typing works as always.

- **Imported skills are not taken into memory unreviewed.** Copies of agent
  skills imported from your disk are kept in the brain's knowledge folder so
  they travel with it, and were read into memory there as if they were the
  program's own guides. They are skills, used when a message is about them,
  and are no longer read as memories. Only the guides and your own files in
  that folder are taken in without asking, and a path that climbs out of the
  folder is not trusted because of where it starts.

### Voices

- **New voices, free to use for anything.** The three voices 0.13 installed
  (Jenny (Dioco), alba and northern_english_male) were each fine-tuned from a
  voice whose recordings are licensed for research only. They are replaced by
  three trained from scratch on recordings in the public domain: the robot,
  still the default and still a woman's voice spoken as a machine, is now
  made from Cori, a British woman; the woman is LJ Speech and the man is
  Norman, both American. After the update the new voices arrive by
  themselves the first time the program starts (while *May look things up
  about itself* is on; otherwise *Voice (speaking)* shows an Update button),
  a voice you had chosen from the old three becomes the robot, and the old
  files are no longer used. Bulgarian is spoken by the system voice as
  before.

### Credits

- **The voices and parts are credited.** A new card in What it runs on,
  *Credits and licences* (English and Bulgarian), names who made each voice
  and from what (Cori, LJ Speech and Norman, trained by Bryce Beattie from
  LibriVox recordings in the public domain), and credits Piper, whisper.cpp,
  OpenAI's Whisper model, Ollama, and the CAM++ model and ONNX Runtime behind
  "Answer only me". THIRD-PARTY-NOTICES.md lists the same with the pinned
  releases.

### Fixed

- **A question no longer waits behind background learning.** Reading folders
  and learning from the last conversation now step aside while the assistant
  answers or while you speak, and a long piece of learning that is already
  running is stopped and started again afterwards. A question that begins
  while learning is already waiting is waited for as well, rather than
  costing it one of its tries. Stopped a fourth time in a row, that piece is
  left for later: what a folder said is filed the next
  time the program starts, and the conversation is looked at again after its
  next answer. On a four-core computer without a graphics card a question
  asked while a new brain read its own guides used to wait about fourteen
  minutes.

- **A brain from 0.13.0 reads again after the update.** 0.13.0 stored every
  reading of its own guides again on each pass, so its review queue passed
  the two hundred at which reading stops, on every drive. When this version
  first opens such a brain it removes the repeats and the readings of
  skills, files one copy of each guide's reading the way this version does,
  and leaves everything else in the queue (what your documents and
  conversations taught) waiting for you as before. This happens once.

- **A new brain reads its own guides once.** The knowledge folder inside the
  brain was never marked as read, so its first sixty guides were read again
  every ninety seconds for as long as the program ran. It is now read to the
  end and left alone; what the guides say is known at once instead of waiting
  for you in the review queue, and the built-in skills stay skills rather
  than being copied into memory line by line. What a document says is now
  counted under documents in What it knows, not under conversation.

- **Every document in a folder is read whole, and you hear when the folder is
  done.** Folders are read a bite at a time, and a bite could stop in the
  middle of a document: its first sentences were remembered and the rest was
  never read. Each bite now ends between documents. What is left to read is
  counted in documents again, so "I have finished reading" is said once when
  a folder is done, and a folder is no longer reported finished while most
  of it is still unread.

- **The answer on screen stays while background work finishes.** A folder
  bite, or the voice recognition download, that ended during an answer used
  to clear the "Thinking" line or write its own note over it.

- **The status shows when the model does not answer.** The top bar said
  "online" and named the model whenever the program itself was running, even
  with Ollama stopped and every question failing. It now says the model is
  not answering (or is not allowed in your privacy mode), with a "Why?"
  button to the Models view.

- **Telling voices apart keeps working after an update.** The program now
  uses ONNX Runtime 1.31.0 (with onnxruntime_go 1.38.0). If you turned the
  feature on in an earlier version, the old runtime is recognised when the
  program starts and replaced with the matching one in the background, about
  11 MB, without asking again and without teaching it your voice again. With
  looking things up online switched off, the Privacy page shows the part as
  missing and its button fetches it. The refresh and the button never
  download at the same time: pressed while a download runs, the button says
  so instead of starting another.

- **An update on Windows that cannot finish gives you your assistant back.**
  When something else still holds the program file (a virus scanner, a copy
  opened by hand while the update runs), the installer waits a minute,
  changes nothing if the file is still held, and opens the copy that is
  installed, instead of leaving the program closed.

- **A job that breaks no longer shows as working for ever.** When a job in
  the background stopped on an error, the job itself was marked failed but
  the task kept saying "working": nothing was behind it, nobody was told,
  and it was taken up again only at the next start. Now it ends as blocked,
  with the reason, and the conversation that asked is told, as with any
  other stop.

- **Archives cannot write outside their folder through a link.** The parts
  setup unpacks were already checked name by name; a link inside an archive
  could still point a later file elsewhere. Links that lead outside are not
  made, and nothing is written through one. (Every archive is also checked
  against its SHA-256 before it is opened.)

## 0.13.0 (2026-11-08)

### Your rules

- **Say it once and it becomes a rule, if you say yes.** "From now on,
  always ask me before you send anything", „никога не трий без да ме питаш",
  "it's pointless to write who is writing at the top of an email": a card
  under the answer proposes it in your own words, with the message it came
  from. Keep it, change it first, or say it is not a rule; nothing becomes a
  rule by itself, and a declined sentence is not proposed again.
- **Rules are followed, not only remembered.** They are read before every
  answer and every step of a goal, and checked before anything goes out or
  stays (sending, posting, commits, changing files, paying, deleting), and
  again afterwards. A rule that plainly forbids an action stops it and says
  which rule, whatever else is allowed; one whose words go further than can
  be checked ("never email clients") asks you instead, with the rule beside
  the question.
- **A Rules page** lists them with where and when each came from and what it
  does to an action, with a switch, an editor and a delete each.

### The last look before anything goes out

- **Every email the assistant sends is polished before you are asked**: what
  the reader already sees (who is writing, the subject again), sentences that
  say nothing, anything said twice and sure spelling slips are taken out, and
  placeholders such as "[Name]", a wrong weekday or a machine talking about
  itself are pointed at. The question shows the words as they will go and
  what was changed; a message with a placeholder left in is not sent; after
  sending it is shown again with where it went, from which address and when.
  The Writing page has the same **Last look before sending**.

### Claude Code, Codex and Cursor's agent as helpers

- **Ask a coding agent on this computer**, signed in with your own account,
  to do one task in a folder you choose: only read (the default), change
  files in that folder without running commands, or full access, which is
  asked about every time even when everything else is allowed. Your rules go
  with the task, the answer comes back with every file the folder shows it
  added, changed or removed and the commands it ran, and the question says
  how its allowance is being spent. No sign-in is read or kept, and no API
  key is passed to it.

### Looking after this computer

- **"Can I restart?"**: answered from the machine: a newer kernel waiting and
  whether its drivers built by DKMS (a USB Wi-Fi adapter's, a graphics
  card's) are ready for it, software being installed, the assistant's own
  work still running, work not committed or not pushed. On the System page
  and in conversation. Linux.
- **Leftovers**: a headless browser, a virtual display, a waiting command, a
  log follower or a small web server whose job is over, started by the
  assistant or orphaned (never your own programs or services), listed and
  stopped only with your yes.
- **After a power cut** the assistant says so and when it was last seen
  working; a task it was running is parked with that reason.

### Fixed

- **Offline, the Updates card no longer says "Everything is current".** When
  a check could not be made (no network, or the daily check switched off) it
  says that nothing it could check is out of date and points to the row that
  explains why.

## 0.12.0 (2026-11-08)

### Installing and updating, with the least effort

- **Ubuntu: one line, then updates come by themselves.** The assistant has its
  own apt repository, signed with its own key and published with every
  release (`https://pnscripts.github.io/pn-scripts-assistant/apt`). One line
  adds it, `sudo apt install pn-scripts-assistant` installs, and from then on
  **Software Updater** brings each new version with your other updates
  (`sudo apt upgrade` does the same). The `.deb` adds the same repository when
  installed by hand, as Chrome and VS Code do; delete
  `/etc/apt/sources.list.d/pn-scripts-assistant.sources` to stop it, and
  `apt purge` removes it.
- **A new version is announced in the window.** A line across the top and the
  *What it runs on* page say when one is out, with both version numbers. The
  check is one request a day to GitHub's public releases page with nothing
  about you in it; it can be switched off there, and it says so plainly when
  there is no network.
- **Windows: one click updates it.** *Update now* downloads the new installer
  from the release, accepts it only if its SHA-256 matches the release's
  `SHA256SUMS`, closes the assistant, installs over it and opens it again.
  Nothing it learned is touched. The portable zip is never replaced by itself:
  its button opens the release page.
- **`pn-scripts-assistant update`** does the same from a terminal on Linux,
  and `update --check` only asks.
- Installing and updating are explained first in the guides, in English and
  Bulgarian.

### Proved like a user

- A clean Ubuntu 24.04 adds the repository with the documented line, installs
  the previous version from it and updates with `apt upgrade`, after every
  release.
- On a Windows runner an older installed copy is told a new version is out,
  and the same request the button sends downloads, checks and installs it; the
  program closes, the new version opens, the brain stays.
- winget manifests are written from every published release, checked with
  `winget validate`, and the previous and newest versions are installed the
  way winget installs them (its download, hash check and switches); the
  manifests are attached to the release, ready for the winget community
  repository.

## 0.11.0 (2026-11-08)

### Changed

- **An idle window no longer keeps the processor busy.** A minute after the
  last key or mouse movement the page rests: every poller and animation is
  held and one quiet connection (`/api/pulse`) stays open, which wakes it the
  moment the assistant starts answering, speaks, hears somebody or wants a
  decision. Minimised or hidden, even that connection closes. Measured on
  four cores without a graphics card, the untouched window went from 45 % of
  a core (and up to 86 % more in the display server) to about 2 % (and 1 %);
  hidden, about 0.5 %. With *reduce motion* on, it rests after ten seconds.
  CI now fails if the resting or hidden window costs more than its budget.
- **Background reading stays out of the way.** PDFs read while learning are
  read at low priority (nice 10 and idle I/O on Linux, below-normal on
  Windows).
- **The microphone level is asked for once a second, not eleven times, while
  no microphone is open.** One script that was loaded twice (two copies of
  every poller on the Devices page) is loaded once.

### Windows

- **Moving the window to a screen with different scaling** resizes it to what
  Windows suggests, and **minimising it** tells the page it is not seen, so
  the page rests. Both are proved on a Windows runner.

### Documents

- **Installing, setting up and troubleshooting are now in Bulgarian too**, as
  is the list of known limits.
- **A stranger's install is proved on the published files**: on every release
  a clean Ubuntu 24.04 runner installs the published `.deb` with `sudo apt
  install`, starts it, opens its window and removes it; a clean Windows runner
  installs, opens and removes the published installer. Following the guide to
  the letter found two faults, both fixed: `sha256sum -c SHA256SUMS` failed
  for anyone who downloaded one file (now `--ignore-missing`), and the guide
  named the wrong folder for the brain on Windows.

### Fixed

- **The memory map can be reached again, and reads at a glance.** With the
  panels standing in their world, the memory map had no way in; *What it
  knows* now has a button for it. Memories are drawn larger (and at full
  size on high-density screens), the lines brighter, the network fills the
  panel, and the projects and best-connected memories carry their names.
- **A resting window keeps its numbers current** while the assistant learns
  in the background: they are refreshed once a minute without waking the
  page.
- **"Nothing needs a decision" no longer sits above things waiting for a
  decision**, and the system monitor's button and note are no longer cut off
  at the panel's edge on 1366×768 and 1440×900 screens.
- **Proofreading leaves correct Bulgarian alone in more places.** It no
  longer asks for a comma inside „който и да е“, „в случай че“ or
  „включително когато“; keeps the full article on the subject of a „да“
  clause („без кандидатът да знае“); reads „по точно една причина“ as the
  preposition; knows „цит.“ as an abbreviation; lets questions listed inside
  brackets run on in small letters; does not take a spreadsheet error such as
  `#REF!` for the end of a sentence; does not judge „в“ and „във“ across code;
  pairs quotation marks across paragraphs, so a quoted letter is not
  reported as unclosed; and pairs brackets across the lines of one
  paragraph, so text wrapped by an editor is not either.
- **The built-in skills' Bulgarian reads clean.** One real slip was corrected
  („с `NULL`“), examples that show mistakes on purpose are marked as such, and
  a test now keeps every Bulgarian skill free of findings.

## 0.10.0 (2026-11-01)

### Security

An independent review of everything added since 0.4 found these; all are
fixed, each with a test.

- **Setup could be driven by another web page.** The setup screen's own small
  server had no check of where a request came from, so a page open in your
  browser could have switched every approval off or pointed the assistant at
  another server. Setup now answers only its own page on this computer, and
  everything that changes something must be sent as a change (POST).
- **Goal mode no longer reads protected files without asking.** Keys,
  passwords and the other protected places are asked about in goal mode too.
  Commands handed to a shell as text (`bash -c`, `cmd /c`, PowerShell
  `-Command`) are judged by what they run, so deleting with them is asked
  about like `rm`; an encoded PowerShell command is always asked about. On
  Windows, cmd and PowerShell commands are never treated as confined.
- **A folder name cannot carry a second mail command.** A mailbox name with a
  line break in it is refused instead of being sent to the mail server.
- **Paired phones read, the computer decides.** A device paired for talking
  can no longer change the mailbox, write or import files by path, start goal
  work, change skills, providers, devices or the tunnel.
- **A saved mail password stays with its server.** Changing the account or a
  mail server now needs the password typed again.
- **The yes sends the words it showed.** A draft edited after you were asked
  to send it is not sent; you are asked again.
- **Web pages are checked at the moment of connecting**, so a name that
  changes its address after the check (DNS rebinding) cannot reach this
  computer or the local network. A proxy set in the environment is not used
  while that check is on.
- **Translations are written as new files only**, never through a link, and
  where they are written is held to the same protection as what is read.
- **Spreadsheet cells in originality reports cannot run as formulas.**
- **Answers of the assistant's API are not kept in the window's cache**, which
  is not encrypted.
- **On Windows the window stays on the assistant's own pages**: anything else
  opens in your browser, and the developer tools are off.

### Changed

- **Its own icon on Windows.** The window, the taskbar, the Start menu and
  desktop shortcuts, the installer and the entry under *Settings → Apps* show
  the assistant's icon instead of the blank default one.
- **Linux and Windows only.** Releases no longer carry macOS files; the
  downloads are the Ubuntu/Debian package and the Windows installer and zip.
  The source still compiles for macOS, unsupported.

### Checked

- **Updating from 0.8 keeps everything.** A brain written by 0.8.1
  (conversations with their sources, memories, the record of what it did, mail
  drafts, to-dos, lessons and questions, research reports, customer answers,
  invoices, goals and reminders) opens in this version with every record
  readable and nothing stored in the clear. `scripts/upgrade-check.sh` repeats
  the check for any earlier release.

### Documentation

- **Known limits**, written down: [docs/guide/known-limits.md](docs/guide/known-limits.md)
  says what this version does not do or has not been seen doing, per system,
  for models and providers, safety, mail, devices and languages.
- The roadmap and the developer guide say where things stand on 31 October
  2026 (two systems, the Windows window, current size of the code).

### Fixed

- The Learning page no longer says "1 topics · 1 questions".

## 0.9.0 (2026-10-31)

### Added

- **Its own window on Windows.** The assistant no longer opens as a browser
  tab on Windows: it has a window of its own, drawn by Microsoft Edge
  WebView2, which Windows 11 includes and almost every Windows 10 has. Links
  to sources and downloads open in your usual browser. Where WebView2 is
  missing it opens in the browser as before. Both Windows downloads carry
  Microsoft's `WebView2Loader.dll` beside the program, with its licence.

### Fixed

- **The proofreader leaves code alone.** Fenced code blocks and `inline
  code` in Markdown are no longer checked, on the Writing page and in the
  proofread tool: a selector, a query or a shell line is not a sentence.
  On the built-in skill pack this took the Bulgarian findings from 470 to 13.
- **Unticked checklist boxes are not slips.** "- [ ]" was reported as a space
  before a bracket, and applying the sure findings turned it into "[]".
- A task test that could fail now and again on a busy machine, because the
  task it started was still writing when its folder was removed, now stops
  and waits for the task first.

## 0.8.1 (2026-10-27)

### Added

- **The whole built-in skill pack: 137 skills in 32 areas, in English and
  Bulgarian.** Besides the areas of 0.8.0: writing and editing, email,
  e-commerce, project management, productivity, small-business finance and
  bookkeeping, legal-document basics, health and fitness information,
  cooking and home, travel, personal finance, game design, career and CV,
  family organisation, cars and gardening. Skills on money, law and health
  give general orientation and say when a professional is needed; the
  Bulgarian VAT skill follows the VAT Act in force from 1 January 2026
  (registration when the turnover of a calendar year exceeds the threshold).

## 0.8.0 (2026-10-27)

### Added

- **Skills.** A new Skills page lists every skill the assistant can follow,
  with a badge for where it came from: built in (in Bulgarian too when the
  screen is in Bulgarian), read from the skill folders of other agents on
  the computer (SKILL.md folders as Claude Code keeps them, and plain
  playbook files), from the assistant's own `my-skills` folder, or written
  by its owner, whose own win over any of the same name. Search, a filter,
  a switch for each skill (a skill switched off is not offered at all), the
  folders skills are read from with how many each holds, folders of your
  own, and Reload, which reads every folder again; start and every learning
  pass do the same, so a skill added or changed anywhere is picked up. The
  program can carry a built-in skill pack (each skill with its Bulgarian
  version, references and scripts, written into the brain on start). A
  skill is instructions, not permission: its scripts run only as commands
  you approve.
- **43 built-in skills in English and Bulgarian**, in 16 areas: research
  and fact-checking, summarising, translation, software development, data
  and spreadsheets, design and UI, marketing and SEO, social media, sales
  and customer support, HR and hiring, education, languages, security and
  privacy, 3D and Blender, audio and video, photography. More areas follow
  as each skill passes its review.

### Changed

- With a hundred skills on hand, the built-in pack's skills and the ones
  read from skill folders are offered only when a request shares two words
  of what a skill is for (or names it), three at most per turn, so they never
  crowd out the tools that do the work; a request in Bulgarian finds them
  by their Bulgarian description.

## 0.7.0 (2026-10-26)

### Added

- **Learning, with the assistant as a tutor.** A new Learning page, and the
  same in the chat ("teach me fractions for a ten-year-old", "quiz me",
  "what should I revise?"). Name any topic and a level (child, beginner,
  intermediate or advanced) for a lesson in one clear shape: the goal, what
  to know first, small steps each with a worked example, common mistakes,
  questions to check yourself with their answers folded away, and what to
  learn next. Practice questions (choices, numbers, short answers) come one
  at a time without their answers. Answers are marked by rules wherever a
  rule can tell (a letter or the option's words, a number however it is
  written (12,5, 1/3, "120 cm"), a short answer whatever its capitals) and
  otherwise judged by the model against the expected answer, or by you when
  there is no model. Missed questions come back in minutes, right ones
  tomorrow, then in three days, a week and a month, until they count as
  learnt; the page lists every topic with its progress and what is due. A
  tutor specialist teaches with only these tools and reading, never writing.
- **Research with sources.** A new Research page, and the same in the chat
  ("research … with sources"). The assistant plans the searches, reads the
  best sources it finds (official and scholarly first, forums last, never
  more than two pages from one site) and writes a report from them only: a
  short answer, what the sources say, where they disagree and what they do
  not settle, with a number after every claim and a list of sources saying
  what kind of place each is, its date and when it was read. Then every
  sentence is checked against its own source: citations to sources that do
  not exist are removed, and a claim with no source, a figure that is in
  none of its sources, or a sentence that shares almost no words with its
  source is marked and put to a fact checker that sees only the source's
  passage. Reports are kept, sealed, and download as Markdown. **Check a
  text against its sources** does the same for any text that cites [1],
  [2] … with web addresses or files. A fact-checker specialist joins the
  researcher. Research reads the web, so it is off while privacy keeps the
  machine to itself.
- **Customer replies for a small business.** A new Customers page, and the
  same in the chat ("answer this customer"). Replies are written only from
  the business's own answer book and the documents in its folder (prices,
  terms, hours; text, PDF, Word, OpenDocument, spreadsheets), in the
  customer's language, in a friendly or formal tone, with its signature.
  Each message is told apart (question, order, complaint, refund,
  cancellation) and each reply checked before the owner sees it: what the
  business's words do not answer is left as [[ASK: …]] for the owner, a
  promise of money or time nobody has made and a figure the business never
  gave are marked, and so is anything on the owner's "always leave to me"
  list. A reply is kept as a mail draft that waits for a yes like any
  other, and a draft with a gap still in it cannot be sent. A corrected
  reply can be saved in the answer book. A customer-care specialist writes
  drafts only.
- **Tables, with every total checked.** A new Tables page, and the same in
  the chat ("total my expenses by category"). A .csv, .tsv, .xlsx or .ods
  table is looked over first: each column's sum, range and average, cells
  that are not numbers (by row), rows entered twice, and every "Total" row
  compared with what its rows really add up to. Numbers are read however
  they are written (1 234,56 or 1,234.56, лв., €, %, a negative in
  brackets), each column deciding its decimal mark, and 1,250 is never
  guessed. A question becomes a recipe the model writes but never
  calculates; the program carries it out exactly (filters, a new column
  from a formula, groups, sums, averages, the largest first, a forecast by
  average or trend), leaves the sheet's own totals out so nothing counts
  twice, and checks every total a second way from the source rows. The
  result saves as a new workbook with its checks on a sheet of their own,
  never over an existing file. The finance and accounting specialists use
  it instead of adding up themselves. The .xlsx writer now writes several
  sheets, and .ods tables are read cell by cell.
- **Invoices and VAT: information, not advice.** A new Invoices & VAT page,
  and the same in the chat. An invoice register of sales and purchases,
  typed in, read from a PDF, Word file or scan, or imported from a table,
  every invoice checked as it is added: VAT exactly the rate of the net to
  the cent, the total the net and the VAT, a rate the country has, the basis
  for a zero rate, no VAT under reverse charge, the country's invoice
  number form, a plausible VAT number, no date in the future, no issued
  number twice, and gaps in the numbering shown. A month's VAT by rate, the
  amount to pay or deduct and its due date, and the year's sales against
  the registration threshold. Bulgaria's rules come from the VAT Act in
  force from 1 January 2026, each with its article, a link to the source and
  the date it was checked (20 % and 9 %, €51,130, the 14th of the next
  month, invoices within 5 days, ten-digit numbers); for another country
  the owner gives the rates and nothing is said about its law. Nothing is
  ever filed. The accountant specialist uses these tools.
- **Filling in PDF forms.** A new PDF forms page, and the same in the chat
  ("fill in this application"). A form's fields are read (text,
  checkboxes, radio buttons, lists, with their choices and whether they are
  required or read-only) and the form is filled into a new file beside the
  original, which is never changed and never written over. Every value is
  read back from the new file before it is saved, and a value a field
  cannot take is said while the rest is filled. Every filled value is drawn
  into the form so it shows the same in every reader: Helvetica for plain
  Latin text, otherwise a font from this computer that has the letters
  (Cyrillic included), embedded with only the letters used. Works with old
  and compressed (PDF 1.5+) files alike, and mends a damaged cross-reference
  table; encrypted and signed PDFs are left alone. No new library: the
  program reads and writes the PDF itself, as an incremental update.

## 0.6.0 (2026-10-26)

### Added

- **Writing and proofreading, in English and Bulgarian.** A new Writing page,
  and the same in the chat ("proofread this", "make it more formal"). The
  proofreading uses rules rather than a model (instant, offline, nothing
  leaves the computer), and every correction says why: doubled words,
  spacing, Latin letters hidden in Cyrillic words, в/във and с/със, ѝ, „не“
  apart from a verb, по-/най-, the full article after a preposition, the comma
  before че, защото, но and който, „…“ quotes; a/an, could of, more then, I.
  Sure corrections are ticked and made in one press; the rest are yours to
  decide. Choose a tone (formal, friendly, concise, persuasive, simple,
  polite) and a word limit to have them checked too, or have the text
  rewritten in that tone and see the changes before keeping them. Compare
  two versions word by word, on the page or with "what changed?".
- **Translation with your own glossary.** Translate a text, or a file into a
  new file beside it with its layout kept: Word and OpenDocument (styles,
  tables, headers, pictures), subtitles (timings kept), Markdown (code left
  alone) and plain text; the original is never replaced. Keep a glossary of
  agreed translations (add terms one by one, paste them from a spreadsheet,
  or save them as one), and every translation follows it and is checked: a
  term not translated as agreed, or a number, address or link that went
  missing, is listed with the result. A new Translation page, in English and
  Bulgarian, and a translator specialist for longer jobs.
- **Scans, photos and spreadsheets.** Scans and photos (a scanned contract,
  a photo of a receipt, a PDF with no text in it) are read on this computer,
  by Tesseract or by a local model that can see, and say they came from a
  scan. Spreadsheets are written as real .xlsx files (bold frozen header,
  numbers as numbers) and read back as rows with their numbers, every sheet
  by name; OpenDocument files are read without LibreOffice. Tesseract and the
  PDF tools can be installed from the list of what a task needs.
- **Mail, sorted, with replies that wait for your yes.** A new Mail page sorts
  new mail from its headers (suspicious first, then what needs a reply, then
  people, then newsletters and notifications by sender) from your mail
  server or from Thunderbird. Replies are drafted in the message's language
  and tone and kept waiting; each is sent only when you press Send on it, as
  it stands, and is recorded in What I did. Sending a draft from the chat
  always asks, even when everything else is allowed. Optionally, a one-line
  summary of new mail every morning.
- **Plan: what is next, to-do lists and your online calendar.** A new Plan
  page puts the diary, your online calendar, reminders and due to-dos in one
  time order, overdue first. Keep to-do lists by name, with an optional due
  day, ticked off in one click. Connect a CalDAV calendar (Nextcloud,
  Fastmail, iCloud and others) with an app password: the server is checked
  before anything is kept, its appointments appear under What is next, and
  new ones can be added, never changed or deleted. Also in the chat: "what
  is next?", "put milk on the shopping list".
- **Answers say where they came from.** Each answer lists its sources (things
  it remembers with the file they came from, files and web pages it read,
  search results), numbered, and a written answer ends each sentence that
  relies on one with its number, like [2]. A number that points nowhere is
  taken out before the answer is shown. Open a web source in your browser or
  a file's folder from the list; the list stays with the conversation.
- **What I did and why.** A new page lists every action, every action put to
  you and every refusal, with the request behind it, the specialist, the
  model and why it was chosen, what it was given and returned, and whether
  anything left the computer. Filter by period, by changes, or by what left.
- **Control.** The permissions page is now Control: every capability says
  whether it can send anything off this computer and what, has an on/off
  switch, and can be filtered; citing sources is switched here too. These
  pages, and the sources, are in English and Bulgarian, following the
  language you speak to it in.

- **Each step gets the model its work needs.** A job's steps are thought with
  the model their expert's work calls for (code, hard thinking, speed,
  pictures), chosen from what is installed at that moment, with the reason
  shown; a model that keeps failing gives way to the next.
- **One question at a time.** When it needs to ask, it asks one question with
  two to four answers to click, the recommended one first; reply with a
  number, a word or your own sentence.
- **Starting knowledge inside the program.** A new brain gets short guides in
  its knowledge folder (getting started, portable copy and USB, the scam
  guard, experts and models, trusted sources). Updates refresh the guides you
  have not changed and never touch the ones you have.

### Changed

- **Specialists for every field, and only when needed.** Business strategist,
  finance analyst, accountant, legal specialist, marketing specialist and
  music producer join the developers, writer, designer and researcher, each
  with only the tools its work needs.
- **Original and meaningful before finished.** Whatever a job produces (a
  game, a logo, a jingle, a story, a strategy, a contract draft) is checked
  by the specialists of the fields it touches (trademarks, look, sound, game
  rules, text and meaning, money, tax, law, business), side by side, and only
  for the sides it has; why each check was or was not used is in the task,
  and the findings have their own "Originality and meaning" section in the
  final report. New guides: "How I work" and
  "Originality and licences", in English and Bulgarian.
- **Works on goals on its own.** One setting, agreed to once: a goal is
  planned, staffed, provisioned and finished end to end. When no model here
  fits a step, the largest one that fits the computer's memory and disk is
  downloaded and its checksum verified, falling back to the next on failure;
  user-level tools are installed from their official sources with their
  published checksums; each goal that makes something works in a folder of
  its own; the report lists what was put on the computer. Only four things
  are still asked: a payment or a paid service, sending or publishing in your
  name, deleting files outside the goal's folder, and a change to the whole
  system. Only what it downloaded itself is ever offered for removal.
- **The goal-mode consent says what privacy does not cover.** Models, tools
  and integrations are downloaded from the internet even when privacy is
  "nothing leaves this machine"; the consent says so, and that those
  downloads send nothing about you. Settings show the same words the program
  enforces.
- **Integrations a goal needs are found and added on their own.** From the
  built-in catalogue first, then the official MCP registry, only from
  trusted publishers (add your own in integrations/trusted.json), pinned to
  one version from npm or PyPI, running on this computer and needing no
  account or secret, and only while privacy allows it. Each is reviewed
  before anything is downloaded, given to the one specialist that needs it,
  and the tools the server says destroy are not offered. The registry is
  searched with a short word for the kind of tool, never your words.
- **Unused downloads are removed on their own.** Once a day, models, tools
  and integrations that goal mode downloaded and nobody has used for 30 days
  are removed and the removal is proven; never anything you installed or set
  by name, and nothing while a job is under way. A failed removal is tried
  again the next day.
- **A goal is tested from the request to the report.** "Make me a space
  strategy game", with goal mode on and privacy set to this computer only,
  runs on a brain of its own against a fake model library and tool source:
  the plan, the specialists, a model and a tool downloaded and checked, the
  work in the goal's own folder, the originality checks and one report,
  with nobody asked anything.

### Fixed

- The diary said appointment times in UTC rather than local time, so an
  appointment at two in Sofia was read as noon and a whole day as the evening
  before.
- On a computer without graphics acceleration goal mode no longer downloads
  the largest model that fits in memory (minutes per answer); it chooses one
  that answers in reasonable time.
- When nothing here could write code, goal mode now downloads a model that
  can, instead of stopping the goal.
- The general assistant is no longer limited to a personal assistant's mail
  and diary tools, and a specialist is offered only the tools it may use, so
  steps no longer go round between specialists until they fail.
- A "strategy game" no longer brings a business strategist; music a plan
  makes brings the sound check even when the request never said "sound".
- Installs in goal mode wait for the result, are recorded and can be removed
  again; the report says work was done without asking because of goal mode.
- A data race when steps of one job ran side by side.
- **Originality checks with real tools.** Names are searched in trademark
  registers, app and game stores and the web; a game's one sentence is
  compared with the closest titles; pictures are compared with reference
  pictures you give (resized, recoloured and mirrored copies are found);
  melodies in MIDI files and code are compared, in any key, with well-known
  public-domain themes. Findings go into a report (item, aspect, finding,
  risk, action), saved as a table and a CSV sheet to download. "Audit the
  originality of <folder>" checks a whole catalogue, each item only for what
  it has, side by side; your own works are reported, never changed.
- **Fixed by itself.** When a check finds something in what the assistant
  made, the one who made it changes it and the same specialist checks again;
  the report says what was changed.
- **Plain wording on the screens.** The brain is now explained where its
  copies are kept: it is the assistant's knowledge base, everything it has
  learned, remembered and been told, in one folder. Team members are called
  specialists, learned ways of working are called procedures, and "ships
  with" became "included with".

- **A moved brain does not learn its own knowledge again.** Files inside the
  brain's folder are remembered relative to it (`@brain/knowledge/…`), and
  what was learned before is rewritten that way on the next start, so a brain
  on a USB stick or another computer keeps one copy of each fact.
- **Each expert runs only its own tools**, also when everything is allowed.
  A step that reaches for another expert's tool is handed, without asking
  you, to an expert who has it (a specialist first, the general assistant
  only when no specialist does).
- The built-in playbooks are only what every user needs: asking, planning a
  goal, mail, documents and the scam guard. Procedures specific to one
  business are no longer shipped in the program.

## 0.5.0 (2026-10-23)

It knows what your other agents know, carries its knowledge with it, and
looks twice at every message before you act on it.

### Added

- **Agent skills become playbooks.** On start and on every round of the
  learning, every `SKILL.md` under `~/.claude/skills` (and any folder listed
  in `BRAIN_SKILL_FOLDERS`) becomes a playbook: its description says when,
  its text (up to 6,000 characters) says how, with a pointer to the full
  file. A changed skill is refreshed; a skill you wrote or taught yourself is
  never overwritten: remove the `imported:` line from a playbook to make it
  yours.
- **A knowledge folder inside the brain.** `knowledge/` in the brain's folder
  is always learned, and is stored relative to the brain, so a brain on a USB
  stick or opened through Remote has the same documents on any machine.
  Imported skills are copied there with their references (never secrets,
  databases or caches), so their playbooks keep working where the agent is
  not installed.
- **A portable copy.** The Windows zip now runs without installing
  anything: the brain is kept in `PN-SCRIPTS-ASSISTANT-DATA` beside the
  program, so the folder works from a USB stick, and the computer it runs on
  does not remember it. On Linux, put a file named `PORTABLE` beside the
  program for the same. The installer and the .deb keep the brain in your
  account, as before.
- **A scam guard.** Every message `read_mailbox` and `read_email` read is
  checked (a sender domain that does not exist, look-alike brands and links,
  replies that go elsewhere, pressure combined with a request for passwords,
  money or access), and the verdict is written under it. Lists flag the
  obvious ones from the headers. A new `scam_guard` playbook says what to do
  next. Domains are looked up only when privacy allows the web. Mail read
  over IMAP brings its Reply-To along, and the addresses behind the links of
  an HTML message are listed under its text, so a link hidden behind
  "Verify your account" is checked too.

### Security

- Built with Go 1.26.10, which fixes GO-2026-6809 in `crypto/x509`
  (found by govulncheck in CI on 2026-10-23).

## 0.4.0 (2026-10-11)

Everything is allowed out of the box and still recorded, what it keeps about
you is encrypted at rest, it already knows how the work here is done, and the
first meeting is a conversation. See ADR 0007 and ADR 0008.

### Before you update, read this

- **The first start encrypts your brain, and shows a recovery key once.**
  Write it down or save it as a file before you press "I have kept it"; it is
  never shown again. Without it, the brain cannot be opened on another
  computer, or on this one if its keyring is lost.
- **Older versions cannot read an encrypted brain.** There is no way back to
  0.3.0 with the same data once 0.4.0 has started on it. The copy taken before
  sealing (`brain.sqlite.before-sealing.pnsealed`) is itself sealed, so if you
  might want to go back, copy the brain's folder somewhere safe before the
  first start.
- **Everything is allowed by default**, including on an existing install,
  which is switched over once. If you want the old limits, set
  `BRAIN_CONFINE=1` before you start it.

### What you will notice

- **Everything allowed, still recorded.** Privacy starts at `open`, nothing is
  asked before it acts, and nothing is confined: installing, sending mail,
  hiring, integrations, work outside a project, protected files, local
  addresses. Claude Code and Codex run with their own permission checks off.
  An existing install is switched over once, on upgrade. `BRAIN_CONFINE=1` puts
  every limit back. Every tool call is still written down, and a tool you
  refused by name stays refused.
- **Twelve built-in playbooks**, versioned, offered when their words come up:
  building and publishing HTML5 games on itch.io and Game Jolt, building
  products, shipping pnscripts.com, WordPress.org review, social profiles,
  naming, the sales hold, GitHub costs, machine load and the AI brain. A skill
  of your own with the same name wins.
- **It can drive a Chrome of its own** (`drive_browser`), signed in once by
  you, and **read Thunderbird's mail folders** (`read_mailbox`).
- **Encrypted at rest.** Conversations, memories, the record of every tool
  call, the profile, the voiceprint, credentials, your name and the log are
  sealed so only the program can read them; the key is in this computer's
  keyring. An existing brain is sealed in place on the first start, with a
  proved sealed copy first and safe against a power cut. You are shown a
  recovery key once; on another computer the brain opens with it.
- **More room to work.** Commands may run for three hours, a turn may take
  thirty steps, a task four hours; bigger downloads and models install
  without asking; root is asked for through the system's own password dialog
  (`run_as_admin`).
- **No naming form and no greeting formula.** The first meeting is a
  conversation; your name, its name and your language are picked up from what
  you say.
- **The copyright holder is the company**, ПН СКРИПТС ЕООД (PN Scripts),
  in the licence, the package and the Windows installer. Security reports and
  the package's maintainer address go to office@pnscripts.com. The licence is
  still MIT.

### Smaller fixes

- Built with Go 1.26.9, which closes twelve vulnerabilities govulncheck
  found in the standard library of 1.26.6 (`net/http`, `net/textproto`,
  `crypto/tls`, `html/template`). Nothing in this code changed for it.

## 0.3.0 (2026-10-06)

Two settings that had quietly become one are two again, the Models view says
something true about every model, and mail goes to the server that sends it.

### What you will notice

- **The permission level and privacy are independent.** Loading `brain.conf`
  used to raise the permission level to match privacy, so somebody who chose
  "ask every time" with privacy open was acting freely again after a restart.
  Setup coupled them the other way. Now each is read as written, and setup
  asks about privacy separately. The interface and the documentation say what
  each one actually does: in open mode the memory recalled for a turn goes to
  the hosted provider with the messages; the database itself stays here.
- **The Models view lists sizes, not "undefined".** Each model is one row with
  every size it is published in ("270m", "8x7b" and "e2b" included) and what
  each wants in memory and how it will run on this machine. A model opens on
  the largest size that runs comfortably here rather than the largest that
  merely fits. Model names are shown as typed, not capitalised.
- **Mail goes through the outgoing server.** With the outgoing server left
  blank, mail went to the reading server and failed. An incoming server named
  `imap.<domain>` now sends through `smtp.<domain>`; anything else asks for the
  outgoing server in Settings. A server that accepts and then says nothing no
  longer holds a tool call forever, and every message carries a Message-ID.

### Smaller fixes

- The naming card no longer saves an empty owner under a placeholder name.
- A reminder with nobody named begins "A reminder:", not ", a reminder:".
- The README and installing guide no longer name a version that was never
  published.

## 0.2.2 (2026-09-27)

Every action in both workflows on its current major, and pinned to a commit.

These four were held back on purpose: they run only in the job that publishes
a release, which nothing but a real release can exercise, and merging an
untested change into the path that signs and publishes downloads is how a
release day goes wrong. They go in here because this release is the thing that
tests them: `download-artifact`, `action-gh-release` and
`attest-build-provenance` all ran to produce the files beside this note.

`main` also holds admins to its checks now. It did not, and the consequence
was not theoretical: a commit that failed CI reached `main` because the person
pushing it could bypass the rule. A protection with a hole in it for whoever
is most likely to be in a hurry is not much of a protection.

## 0.2.1 (2026-09-27)

Six jobs had been uploading nothing and passing.

The first release exposed it, which is the only thing that could have: the
publish job went looking for five sets of artifacts and found three. The CLI
and the doctor, for all five systems, and the Linux desktop binary, were built
with `working-directory: clients` and written to `../dist`, the repository
root, while the upload step looked in `clients/dist`. It found no files, said
so in a line nobody reads, and reported success.

`if-no-files-found: error` on every upload in the workflow now, which is the
half of this fix that matters. The path was one wrong word; a step that can
find nothing and call it a success is a shape that will be wrong again.

0.2.0's downloads were complete for anybody installing it: the package, the
disk images and the Windows installer were all there. What was missing is the
command-line tools beside them.

## 0.2.0 (2026-09-27)

The first release anybody outside this machine can download.

It is a large one, and the reason is in the version number below: 0.1.0 was
prepared (it has notes, it has a package) and was never published. There was
no tag and no release, so the README pointed at an empty page. Everything
built since then arrives here at once.

### It can do more

- **An organisation rather than a team.** Jobs, seats and agents who occupy
  them; work goes to a specialist, up to a manager, or past a reviewer. Hiring
  happens from a sentence, from a template, or because a task needed somebody.
  The job catalogues behind it are the real ones, ESCO and O\*NET, fetched by
  setup and read in by the brain itself.
- **Tasks that finish**, with goals, a diary, and jobs that run in the
  background; every task and step says how serious it is, and a critical one
  asks through a grant rather than a prompt.
- **It can see the machine it runs on**: one list of what is installed, what
  is missing, what needs signing in to, and says what it can do from that
  list rather than from a paragraph written months ago.
- **It hires, equips and confines**, and decides for itself how each piece of
  work is done: Claude Code or Codex on your subscription, or a model here.
- **A real browser, pictures, a phone paired in person**, and reaching the
  brain from outside the house when you deliberately open it.
- **A voice that knows when to speak**, how loud the room is, and who is
  speaking.
- **Three voices that make three sounds**, and every system voice choosable by
  name: a robot, a woman, a man, and each underlying variant behind them.
- **The interface stands in one scene** and goes round without a menu.

### It is more honest about itself

- **Everything it does is said once, by the assistant** rather than by a string
  written into the program. The introduction, the help, the first run and the
  greeting are all decided from what is actually installed.
- **Everything is allowed by default**, and the switch that used to quietly
  change privacy when you changed permissions no longer does. They were one
  setting pretending to be two.
- **The tools a turn is given are chosen**, not filtered; the model was being
  sent more schema than it could read.

### Faults fixed

- **Any web page you had open could drive this.** A page in your browser could
  reach the assistant and change things. Both the `Origin` and the `Host` are
  checked before a request is routed now.
- **The model was reading a third of what it was sent.** The context window
  was smaller than the prompt, silently, so the beginning of every long
  conversation was dropped.
- **An answer that took 28 minutes was thrown away at 15.** The work finished;
  the connection had been cut. The three requests that wait on a model set
  their own deadline now.
- **A newer build looked older to `apt`**, so upgrades were refused as
  downgrades. Versions are ordered by a timestamp rather than by a commit hash.
- **Turning the room down could leave a program quiet for good.**
- **Twenty-eight vulnerabilities in the Go toolchain**, fixed by raising it;
  and requests to a model now retry rather than failing on the first refusal.
- **A build without cgo chose a different game engine**: the same source
  behaving differently depending on how it was compiled.

### The product around the program

- **Installers for every system**: the `.deb`, a macOS `.dmg`, and a Windows
  installer, each built on the system it is for.
- **CI on every push and pull request**: formatting, vet, the suite under the
  race detector, a build for each system, `govulncheck`, and the package put
  through `lintian`.
- **The package is byte-for-byte reproducible**, checked between two machines:
  a GitHub runner and the maintainer's desktop build one commit into the same
  file. Three things had leaked into it: the clock, the Go patch version and
  the builder's umask. CI builds it twice on every push and fails if they ever
  stop matching.
- **Every released file carries a signed provenance attestation**, so a
  download can be checked against the workflow and commit that built it.
- **`SECURITY.md`, `CONTRIBUTING.md`, a code of conduct** and issue templates,
  because a project that reads people's files should say how to report a fault
  in it before somebody has to ask.

## 0.1.0 (prepared, never published)

The first version that could be installed rather than built: an Ubuntu
package, a native window, and a brain that remembers. It was built and
checked, and no tag was ever pushed, so it never reached a releases page.
Kept here because the work is real and 0.2.0 stands on it.

The full notes are in
[docs/RELEASE-NOTES-0.1.0.md](docs/RELEASE-NOTES-0.1.0.md).
