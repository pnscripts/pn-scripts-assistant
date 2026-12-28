// Package server exposes the brain over HTTP on the loopback interface.
//
// The interface is a local web page rendered inside a native window, not a site.
// That distinction is why everything here binds to 127.0.0.1 and why there is
// no authentication: the only thing that can reach it is a process on this
// machine. Binding to every interface once put this brain's knowledge endpoints
// on the local network, which is a mistake worth making impossible rather than
// remembering not to make — see Listen.
package server

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"pn-scripts-assistant/internal/brain/appearance"
	"pn-scripts-assistant/internal/brain/brain"
	"pn-scripts-assistant/internal/brain/cite"
	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/desktop"
	"pn-scripts-assistant/internal/brain/learning"
	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/machine"
	"pn-scripts-assistant/internal/brain/models"
	"pn-scripts-assistant/internal/brain/otherprograms"
	"pn-scripts-assistant/internal/brain/pace"
	"pn-scripts-assistant/internal/brain/pair"
	"pn-scripts-assistant/internal/brain/progress"
	"pn-scripts-assistant/internal/brain/quiethours"
	"pn-scripts-assistant/internal/brain/speech"
	"pn-scripts-assistant/internal/brain/storage"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/voiceprint"
	"pn-scripts-assistant/internal/brain/vouch"
	"pn-scripts-assistant/internal/brain/wake"
	"pn-scripts-assistant/internal/business/seat"
)

// Server serves the interface and the API.
type Server struct {
	// phoneNotes: the notes from phones already put on the list (companion.go).
	phoneNotes     phoneNotesSeen
	phoneNotesTurn sync.Mutex

	// pulls are the model downloads started here: under way, or failed
	// (settingsscreen.go).
	pulls pulls

	// local is the download of what this computer still needs (localmodel.go).
	local localFetch

	// outsidePace counts the questions other programs asked this minute
	// (outside.go).
	outsidePace otherprograms.Pace

	// permitPace counts their permission questions by themselves, so that
	// a flood of the one never answers the other (outside.go).
	permitPace otherprograms.Pace

	// desk is what tells the assistant's own window from another program
	// on this computer (desk.go).
	desk *desk

	/*
	 * switching is held from the look at a switch to the write of it, for
	 * the switches kept outside the settings file (a skill, a specialist,
	 * a rule): whether a post widens is judged by what is in force, and a
	 * post judged against one look and written after the window's own
	 * write would put back on what the window had just switched off
	 * (ADR 0009, decision 11; the same fault protect.Change closes).
	 */
	switching sync.Mutex

	// answersKey seals the answers to whoever asks for a seal on this
	// computer (Vouch, package vouch). Nil until the program gives it.
	answersKey []byte

	brain  *brain.Brain
	log    *slog.Logger
	mux    *routeList
	assets http.Handler

	// paired is which devices may reach this from off the machine. Nil until
	// it is loaded, which means nothing but this computer can.
	paired *pair.Book

	// through is the guarded handler, kept so the door itself can be tested
	// without standing up a listener on a network interface.
	through http.Handler

	// What the microphone has recently made of the room, so that a turn which
	// went nowhere can be looked at instead of guessed about.
	heard heardLog

	// greeted keeps the opening line to one per run. See handleGreeting.
	greeted sync.Once

	// present brings the window forward. Set by whatever owns the window, so
	// that a second copy of the program can ask this one to show itself rather
	// than opening another.
	present func()

	// pulseEvery is how often /api/pulse looks for a change; a second when
	// zero. Shorter in tests.
	pulseEvery time.Duration

	// quit closes the program, set by whatever owns the window: the Windows
	// update closes it so its installer can replace the file. Nil means
	// nothing may close it from here.
	quit func()

	// newest is the last answer about the newest release. See upkeep.go.
	newest newestCache

	// agreed is whether the terms of use are accepted, once they are. See
	// terms.go.
	agreed atomic.Bool

	// door is how a network is answered when the program was not started
	// open to one: for a pairing code, and once the network is allowed.
	// See pairdoor.go.
	door door
}

// OnPresent sets what to do when another copy asks this one to come forward.
func (s *Server) OnPresent(show func()) { s.present = show }

// OnQuit sets how the program is closed when an update needs it out of the way.
func (s *Server) OnQuit(quit func()) { s.quit = quit }

// New builds the server and registers its routes.
func New(b *brain.Brain, logger *slog.Logger) *Server {
	s := &Server{brain: b, log: logger, mux: newRouteList(), assets: assetHandler(logger), desk: newDesk(), answersKey: fixedAnswersKey}
	s.permitPace.Most = otherprograms.MostPermissionsAMinute

	/*
	 * Which devices have been let in, read before anything can be served.
	 *
	 * A failure here is reported and not fatal, in the same spirit as the
	 * permissions book: an empty list means nothing off this machine can reach
	 * it, which is the safe way for this to fail and is also how every brain
	 * starts.
	 */
	paired, err := pair.Load(b.Root)
	if err != nil {
		logger.Warn("paired devices could not be read, so none are trusted", "error", err)
	}

	s.paired = paired

	/*
	 * And the brain is told where the record of what was overheard lives.
	 *
	 * The tool that answers "why did you ignore me" is registered with the
	 * other tools, long before anything is listening — this is what joins it
	 * to the thing that hears.
	 */
	brain.Listening = s.recentlyHeard

	// The window's own way in. See desk.go.
	s.mux.HandleFunc("GET /desk/{code}", s.handleDeskPage)
	s.mux.HandleFunc("POST /api/desk/enter", s.handleDeskEnter)

	s.mux.HandleFunc("POST /api/chat", s.handleChat)
	s.mux.HandleFunc("GET /api/status", s.handleStatus)

	// The versioned API, for programs rather than for this page. See v1.go.
	s.mux.HandleFunc("GET /api/v1/version", s.handleV1Version)
	s.mux.HandleFunc("GET /api/v1/activity", s.handleV1Activity)
	s.mux.HandleFunc("GET /api/heard", s.handleHeard)
	s.mux.HandleFunc("GET /api/pace", s.handlePace)
	s.mux.HandleFunc("POST /api/present", s.handlePresent)
	s.mux.HandleFunc("GET /api/mail", s.handleMailStatus)
	s.mux.HandleFunc("POST /api/mail", s.handleMail)
	s.mux.HandleFunc("POST /api/setup", s.handleSetup)
	// What is on this machine, and the one list that takes something away.
	// Not /api/machine, which is the processor and the drives.
	// The trust layer: what it did and why, citing, the page language.
	s.mux.HandleFunc("GET /api/deeds", s.handleDeeds)
	s.mux.HandleFunc("POST /api/settings/cite-sources", s.handleCiteSources)
	s.mux.HandleFunc("GET /api/ui-language", s.handleUILanguage)
	s.mux.HandleFunc("POST /api/open-source", s.handleOpenSource)
	s.mux.HandleFunc("POST /api/answers/report", s.handleReportAnswer)

	// Writing: proofread, compare and rewrite. See writing.go.
	s.mux.HandleFunc("GET /api/writing/tones", s.handleWritingTones)
	s.mux.HandleFunc("POST /api/writing/check", s.handleWritingCheck)
	s.mux.HandleFunc("POST /api/writing/apply", s.handleWritingApply)
	s.mux.HandleFunc("POST /api/writing/compare", s.handleWritingCompare)
	s.mux.HandleFunc("POST /api/writing/rewrite", s.handleWritingRewrite)
	s.mux.HandleFunc("POST /api/writing/polish", s.handlePolish)

	// Translation and the glossary. See translation.go.
	s.mux.HandleFunc("GET /api/glossary", s.handleGlossary)
	s.mux.HandleFunc("GET /api/glossary.csv", s.handleGlossaryCSV)
	s.mux.HandleFunc("POST /api/glossary", s.handleGlossaryAdd)
	s.mux.HandleFunc("POST /api/glossary/remove", s.handleGlossaryRemove)
	s.mux.HandleFunc("POST /api/glossary/import", s.handleGlossaryImport)
	s.mux.HandleFunc("POST /api/translate", s.handleTranslate)
	s.mux.HandleFunc("POST /api/translate/file", s.handleTranslateFile)

	// The mail desk. See maildesk.go.
	s.mux.HandleFunc("GET /api/mail/digest", s.handleMailDigest)
	s.mux.HandleFunc("GET /api/mail/drafts", s.handleDrafts)
	s.mux.HandleFunc("POST /api/mail/drafts/{id}", s.handleDraftChange)
	s.mux.HandleFunc("POST /api/mail/drafts/{id}/discard", s.handleDraftDiscard)
	s.mux.HandleFunc("POST /api/mail/drafts/{id}/notarrived", s.handleDraftNotArrived)
	s.mux.HandleFunc("POST /api/mail/send/{id}", s.handleDraftSend)
	// The Mail screen (interface 2.0 step 5). See mailscreen.go.
	s.mux.HandleFunc("POST /api/mail/check", s.handleMailCheck)
	s.mux.HandleFunc("POST /api/mail/drafts/{id}/files", s.handleDraftFileAdd)
	s.mux.HandleFunc("POST /api/mail/drafts/{id}/files/{file}/remove", s.handleDraftFileRemove)
	s.mux.HandleFunc("GET /api/mail/headers", s.handleMailHeaders)
	s.mux.HandleFunc("POST /api/mail/junk", s.handleMailJunk)
	s.mux.HandleFunc("POST /api/settings/mail-morning", s.handleMailMorning)

	// Plan: what is next, the to-do lists, the online calendar. See plan.go.
	s.mux.HandleFunc("GET /api/plan", s.handlePlan)
	s.mux.HandleFunc("GET /api/todos", s.handleTodos)
	s.mux.HandleFunc("POST /api/todos", s.handleTodoAdd)
	s.mux.HandleFunc("POST /api/todos/{id}/tick", s.handleTodoTick)
	s.mux.HandleFunc("POST /api/todos/{id}/remove", s.handleTodoRemove)
	s.mux.HandleFunc("POST /api/settings/calendar", s.handleCalendarSettings)

	// The Day screen (day.go): the day, a new reminder, Done and Snooze.
	s.mux.HandleFunc("GET /api/day", s.handleDay)
	s.mux.HandleFunc("GET /api/routines", s.handleRoutines)
	s.mux.HandleFunc("POST /api/routines/new", s.handleRoutineNew)
	s.mux.HandleFunc("POST /api/routines/{id}/change", s.handleRoutineChange)
	s.mux.HandleFunc("POST /api/routines/{id}/on", s.handleRoutineOn)
	s.mux.HandleFunc("POST /api/routines/{id}/delete", s.handleRoutineDelete)

	// The Code screen (interface 2.0 step 6): the own coding agent.
	s.mux.HandleFunc("GET /api/code", s.handleCode)
	s.mux.HandleFunc("POST /api/code/start", s.handleCodeStart)
	s.mux.HandleFunc("POST /api/code/answer", s.handleCodeAnswer)
	s.mux.HandleFunc("POST /api/code/fix", s.handleCodeFix)
	s.mux.HandleFunc("POST /api/code/cancel", s.handleCodeCancel)
	s.mux.HandleFunc("POST /api/code/accept", s.handleCodeAccept)
	s.mux.HandleFunc("POST /api/code/undo/{id}", s.handleCodeUndo)
	s.mux.HandleFunc("POST /api/day/reminders", s.handleDayReminder)
	s.mux.HandleFunc("POST /api/day/reminders/{id}/done", s.handleDayReminderDone)
	s.mux.HandleFunc("POST /api/day/reminders/{id}/snooze", s.handleDaySnooze)

	// Learning: lessons, practice questions, review. See study.go.
	s.mux.HandleFunc("GET /api/study", s.handleStudy)
	s.mux.HandleFunc("GET /api/study/{id}", s.handleStudyTopic)
	s.mux.HandleFunc("POST /api/study/lesson", s.handleStudyLesson)
	s.mux.HandleFunc("POST /api/study/quiz", s.handleStudyQuiz)
	s.mux.HandleFunc("POST /api/study/answer", s.handleStudyAnswer)
	s.mux.HandleFunc("POST /api/study/{id}/remove", s.handleStudyRemove)

	// Research with sources: reports, their claims check, and checking a
	// text against its own sources. See research.go.
	s.mux.HandleFunc("GET /api/research", s.handleResearchList)
	s.mux.HandleFunc("GET /api/research/{id}", s.handleResearchOne)
	s.mux.HandleFunc("GET /api/research/{id}/download", s.handleResearchDownload)
	s.mux.HandleFunc("POST /api/research", s.handleResearchRun)
	s.mux.HandleFunc("POST /api/research/check", s.handleResearchCheck)
	s.mux.HandleFunc("POST /api/research/{id}/remove", s.handleResearchRemove)

	// Customers: replies from the business's own words, the answer book,
	// how it wants to sound. See care.go.
	s.mux.HandleFunc("GET /api/care", s.handleCare)
	s.mux.HandleFunc("POST /api/care/profile", s.handleCareProfile)
	s.mux.HandleFunc("POST /api/care/answers", s.handleCareAnswer)
	s.mux.HandleFunc("POST /api/care/answers/{id}/remove", s.handleCareAnswerRemove)
	s.mux.HandleFunc("POST /api/care/reply", s.handleCareReply)
	s.mux.HandleFunc("POST /api/care/keep", s.handleCareKeep)

	// Tables: looked over, calculated and checked, saved. See tables.go.
	s.mux.HandleFunc("POST /api/tables/look", s.handleTablesLook)
	s.mux.HandleFunc("POST /api/tables/calculate", s.handleTablesCalculate)
	s.mux.HandleFunc("POST /api/tables/save", s.handleTablesSave)

	// Invoices and VAT, as information. See books.go.
	s.mux.HandleFunc("GET /api/books", s.handleBooks)
	s.mux.HandleFunc("POST /api/books/settings", s.handleBooksSettings)
	s.mux.HandleFunc("POST /api/books/invoices", s.handleBooksRecord)
	s.mux.HandleFunc("POST /api/books/invoices/{id}/remove", s.handleBooksRemove)
	s.mux.HandleFunc("POST /api/books/read", s.handleBooksRead)
	s.mux.HandleFunc("POST /api/books/import", s.handleBooksImport)
	s.mux.HandleFunc("POST /api/books/summary", s.handleBooksSummary)
	s.mux.HandleFunc("POST /api/books/pack", s.handleBooksPack)

	// PDF forms: fields read, filled into a new file. See forms.go.
	s.mux.HandleFunc("POST /api/forms/fields", s.handleFormFields)
	s.mux.HandleFunc("POST /api/forms/fill", s.handleFormFill)

	s.mux.HandleFunc("GET /api/environment", s.handleEnvironment)
	s.mux.HandleFunc("POST /api/environment/off", s.handleEnvironmentOff)

	s.mux.HandleFunc("GET /api/desktop", s.handleDesktopStatus)
	s.mux.HandleFunc("POST /api/desktop", s.handleDesktop)
	s.mux.HandleFunc("GET /api/memory-map", s.handleMemoryMap)
	s.mux.HandleFunc("GET /api/knowledge", s.handleKnowledge)
	s.mux.HandleFunc("GET /api/activity", s.handleActivity)
	s.mux.HandleFunc("GET /api/conversations/latest", s.handleLatestConversation)
	s.mux.HandleFunc("GET /api/conversations", s.handleConversations)
	s.mux.HandleFunc("GET /api/conversations/{id}", s.handleConversation)
	s.mux.HandleFunc("PATCH /api/conversations/{id}", s.handleRenameConversation)
	s.mux.HandleFunc("DELETE /api/conversations/{id}", s.handleDeleteConversation)
	s.mux.HandleFunc("GET /api/approvals", s.handleApprovals)
	s.mux.HandleFunc("POST /api/approvals/{id}/{decision}", s.handleDecision)
	/*
	 * What it may do on this machine, which is not what may leave it.
	 *
	 * Its own routes rather than more fields on /api/settings, because
	 * permissions are the thing a person comes to look at deliberately and
	 * burying them in a settings blob is how they never get looked at.
	 */
	/*
	 * Connecting to a model that is not on this machine.
	 *
	 * The keys have been in the settings file since the beginning with
	 * nowhere to type one, so using a hosted model meant finding the file and
	 * knowing its name — which is not a feature this program has, it is a
	 * feature its author has.
	 */
	/*
	 * The things in the house.
	 *
	 * The code to talk to Home Assistant has been here the whole time with no
	 * interface at all, so the capability existed in the sense that a library
	 * existed.
	 */
	s.mux.HandleFunc("GET /api/devices", s.handleDevices)
	s.mux.HandleFunc("POST /api/devices/connect", s.handleConnectDevices)
	s.mux.HandleFunc("POST /api/devices/set", s.handleSetDevice)

	s.mux.HandleFunc("GET /api/providers", s.handleProviders)
	s.mux.HandleFunc("POST /api/providers/connect", s.handleConnectProvider)
	s.mux.HandleFunc("POST /api/providers/{name}/test", s.handleTestProvider)

	s.mux.HandleFunc("GET /api/permissions", s.handlePermissions)
	s.mux.HandleFunc("GET /api/vault", s.handleVault)
	s.mux.HandleFunc("GET /api/vault/recovery", s.handleRecovery)
	s.mux.HandleFunc("POST /api/vault/recovery/kept", s.handleRecoveryKept)
	s.mux.HandleFunc("POST /api/permissions/decide", s.handleDecide)
	s.mux.HandleFunc("POST /api/permissions/freedom", s.handleFreedom)
	s.mux.HandleFunc("POST /api/permissions/asking-notice", s.handleAskingNotice)
	s.mux.HandleFunc("POST /api/permissions/look-online", s.handleLookOnline)

	s.mux.HandleFunc("GET /api/lessons", s.handleLessons)
	s.mux.HandleFunc("POST /api/lessons/{id}/{decision}", s.handleLessonDecision)
	s.mux.HandleFunc("GET /api/drives", s.handleDrives)
	s.mux.HandleFunc("GET /api/copies", s.handleCopies)
	s.mux.HandleFunc("POST /api/copies", s.handleKeepCopy)
	s.mux.HandleFunc("POST /api/copies/stop", s.handleStopCopy)
	s.mux.HandleFunc("POST /api/copies/now", s.handleCopyNow)
	s.mux.HandleFunc("POST /api/copies/use", s.handleUseCopy)
	s.mux.HandleFunc("GET /api/places", s.handlePlaces)
	s.mux.HandleFunc("POST /api/places", s.handleWatchPlace)
	s.mux.HandleFunc("POST /api/places/forget", s.handleForgetPlace)
	s.mux.HandleFunc("POST /api/places/rename", s.handleRenamePlace)
	s.mux.HandleFunc("POST /api/places/look", s.handleLookNow)

	// The Documents screen (documents.go): the window's only.
	s.mux.HandleFunc("GET /api/documents", s.handleDocuments)
	s.mux.HandleFunc("GET /api/documents/text", s.handleDocumentText)
	s.mux.HandleFunc("GET /api/documents/search", s.handleDocumentSearch)
	s.mux.HandleFunc("POST /api/documents/pause", s.handleDocumentsPause)
	s.mux.HandleFunc("POST /api/documents/again", s.handleDocumentsAgain)
	s.mux.HandleFunc("POST /api/documents/add", s.handleDocumentsAdd)
	s.mux.HandleFunc("POST /api/documents/recognise", s.handleDocumentsRecognise)
	// The Memory screen (memoryscreen.go): the window's only.
	s.mux.HandleFunc("GET /api/memory/facts", s.handleMemoryFacts)
	s.mux.HandleFunc("POST /api/memory/facts/{id}/forget", s.handleForgetFact)
	s.mux.HandleFunc("POST /api/memory/facts/{id}/back", s.handleBringBackFact)
	s.mux.HandleFunc("POST /api/memory/facts/{id}/correct", s.handleCorrectFact)
	s.mux.HandleFunc("POST /api/memory/export", s.handleExportMemory)
	s.mux.HandleFunc("GET /api/memory/actions", s.handleMemoryActions)
	s.mux.HandleFunc("GET /api/memory/putback", s.handlePutBackPreview)
	s.mux.HandleFunc("POST /api/memory/putback", s.handlePutBack)
	s.mux.HandleFunc("GET /api/voiceprint", s.handleVoiceprint)
	s.mux.HandleFunc("POST /api/voiceprint/teach", s.handleTeachVoice)
	s.mux.HandleFunc("POST /api/voiceprint/forget", s.handleForgetVoice)
	s.mux.HandleFunc("POST /api/voiceprint/install", s.handleInstallVoiceprint)
	s.mux.HandleFunc("GET /api/protection", s.handleProtection)
	s.mux.HandleFunc("POST /api/protection", s.handleSetProtection)
	s.mux.HandleFunc("GET /api/journey", s.handleJourney)
	s.mux.HandleFunc("POST /api/journey/repair", s.handleRepairJourney)
	s.mux.HandleFunc("POST /api/journey/forget", s.handleForgetJourney)
	s.mux.HandleFunc("GET /api/found", s.handleFound)
	s.mux.HandleFunc("POST /api/found/seen", s.handleFoundSeen)
	s.mux.HandleFunc("POST /api/found/undo", s.handleFoundUndo)
	s.mux.HandleFunc("GET /api/home", s.handleWhereItCouldLive)
	s.mux.HandleFunc("POST /api/home", s.handleMoveHome)
	s.mux.HandleFunc("POST /api/speak", s.handleSpeak)
	s.mux.HandleFunc("POST /api/interrupt", s.handleInterrupt)
	s.mux.HandleFunc("POST /api/listen", s.handleListen)
	s.mux.HandleFunc("GET /api/microphones", s.handleMicrophones)
	s.mux.HandleFunc("GET /api/level", s.handleLevel)
	s.mux.HandleFunc("GET /api/pulse", s.handlePulse)
	s.mux.HandleFunc("GET /api/machine", s.handleMachine)
	s.mux.HandleFunc("GET /api/operations", s.handleOperations)
	s.mux.HandleFunc("GET /api/search", s.handleSearch)
	s.mux.HandleFunc("GET /api/progress", s.handleProgress)
	s.mux.HandleFunc("GET /api/steps", s.handleSteps)
	s.mux.HandleFunc("GET /api/background", s.handleBackground)

	// Work that outlives the sentence that asked for it.
	s.mux.HandleFunc("GET /api/tasks", s.handleTasks)
	s.mux.HandleFunc("POST /api/tasks", s.handleStartTask)
	s.mux.HandleFunc("GET /api/tasks/{id}", s.handleTask)
	s.mux.HandleFunc("POST /api/tasks/{id}/stop", s.handleStopTask)
	s.mux.HandleFunc("POST /api/tasks/{id}/resume", s.handleResumeTask)

	// Who it works for, and what it has been taught. Both are files somebody
	// writes, so both can be edited here or in an editor.
	s.mux.HandleFunc("GET /api/profile", s.handleProfile)
	s.mux.HandleFunc("POST /api/profile", s.handleSaveProfile)
	s.mux.HandleFunc("GET /api/skills", s.handleSkills)
	s.mux.HandleFunc("POST /api/skills", s.handleSaveSkill)
	s.mux.HandleFunc("POST /api/skills/reload", s.handleReloadSkills)
	s.mux.HandleFunc("GET /api/skills/catalogue", s.handleSkillCatalogue)

	// Its user's rules: proposals to keep, edit or decline, and the kept ones
	// with a switch each. See rules.go.
	s.mux.HandleFunc("GET /api/rules", s.handleRules)
	s.mux.HandleFunc("POST /api/rules", s.handleRuleAdd)
	s.mux.HandleFunc("POST /api/rules/{id}", s.handleRuleChange)
	s.mux.HandleFunc("POST /api/rules/{id}/decide", s.handleRuleDecide)
	s.mux.HandleFunc("POST /api/rules/{id}/switch", s.handleRuleSwitch)
	s.mux.HandleFunc("DELETE /api/rules/{id}", s.handleRuleRemove)

	// Looking after the machine. See machinecare.go.
	s.mux.HandleFunc("GET /api/machine/care", s.handleMachineCare)
	s.mux.HandleFunc("GET /api/programs", s.handleProgramInventory)
	s.mux.HandleFunc("POST /api/programs/permit", s.handleProgramPermit)
	s.mux.HandleFunc("POST /api/programs/stop", s.handleProgramsStop)
	s.mux.HandleFunc("POST /api/programs/resume", s.handleProgramsResume)
	s.mux.HandleFunc("GET /api/outside", s.handleOutside)
	s.mux.HandleFunc("POST /api/outside/allow", s.handleOutsideAllow)
	s.mux.HandleFunc("POST /api/outside/ask", s.handleOutsideAsk)
	s.mux.HandleFunc("GET /api/outside/actions", s.handleOutsideActions)
	s.mux.HandleFunc("POST /api/outside/actions", s.handleOutsideActionAdd)
	s.mux.HandleFunc("POST /api/outside/actions/remove", s.handleOutsideActionRemove)
	s.mux.HandleFunc("GET /api/outside/connect", s.handleOutsideConnectPlans)
	s.mux.HandleFunc("POST /api/outside/connect", s.handleOutsideConnect)
	s.mux.HandleFunc("POST /api/machine/care/stop", s.handleStopLeftover)
	s.mux.HandleFunc("GET /api/machine/care/watch", s.handleRestartWatchState)
	s.mux.HandleFunc("POST /api/machine/care/watch", s.handleRestartWatch)
	s.mux.HandleFunc("POST /api/settings/skills/{name}", s.handleSkillEnabled)
	s.mux.HandleFunc("POST /api/settings/skill-folders", s.handleSkillFolders)
	s.mux.HandleFunc("DELETE /api/skills/{name}", s.handleForgetSkill)

	// Who does which part of a job.
	// The organisation: what parts there are, what seats are in them, who
	// holds each one, and what work there is in the world to be held.
	s.mux.HandleFunc("GET /api/organisation", s.handleOrganisation)
	s.mux.HandleFunc("POST /api/organisation/units", s.handleSaveUnit)
	s.mux.HandleFunc("POST /api/organisation/units/{name}/reset", s.handleResetUnit)
	s.mux.HandleFunc("POST /api/organisation/agents", s.handleHire)
	s.mux.HandleFunc("DELETE /api/organisation/agents/{name}", s.handleRetire)
	s.mux.HandleFunc("POST /api/organisation/agents/{name}/state", s.handleAgentState)
	s.mux.HandleFunc("GET /api/organisation/memories/{name}", s.handleMemories)
	s.mux.HandleFunc("POST /api/organisation/hire", s.handleHireFor)
	s.mux.HandleFunc("POST /api/organisation/import", s.handleImport)
	s.mux.HandleFunc("GET /api/organisation/imports", s.handleImports)
	s.mux.HandleFunc("POST /api/organisation/imports/{id}/stop", s.handleStopImport)
	s.mux.HandleFunc("GET /api/organisation/jobs", s.handleJobs)
	s.mux.HandleFunc("GET /api/organisation/who", s.handleWhoKnows)

	// Proposals, packages, what the machine has, projects and integrations.
	// See equip.go; everything that decides is at the desk only.
	s.mux.HandleFunc("GET /api/proposals", s.handleProposals)
	s.mux.HandleFunc("POST /api/organisation/hire/{id}/confirm", s.handleConfirmHire)
	s.mux.HandleFunc("POST /api/organisation/hire/{id}/decline", s.handleDecline)
	s.mux.HandleFunc("GET /api/packages", s.handlePackages)
	s.mux.HandleFunc("GET /api/provision", s.handleProvision)
	s.mux.HandleFunc("POST /api/provision/install", s.handleInstall)
	s.mux.HandleFunc("GET /api/inspect", s.handleInspect)
	s.mux.HandleFunc("POST /api/projects/propose", s.handleProposeProject)
	s.mux.HandleFunc("POST /api/projects/{id}/start", s.handleStartProject)
	s.mux.HandleFunc("POST /api/projects/{id}/decline", s.handleDecline)
	s.mux.HandleFunc("GET /api/tasks/{id}/evidence", s.handleEvidence)
	s.mux.HandleFunc("GET /api/integrations", s.handleIntegrations)
	s.mux.HandleFunc("GET /api/resources", s.handleResources)
	s.mux.HandleFunc("POST /api/resources/policy", s.handlePolicy)
	s.mux.HandleFunc("POST /api/resources/refresh", s.handleRefresh)
	s.mux.HandleFunc("POST /api/integrations/own", s.handleOwnIntegration)
	s.mux.HandleFunc("POST /api/integrations/import", s.handleImportIntegration)
	s.mux.HandleFunc("POST /api/integrations/{id}/{action}", s.handleIntegration)
	s.mux.HandleFunc("POST /api/signin/{id}/{action}", s.handleSignIn)

	s.mux.HandleFunc("GET /api/team", s.handleTeam)
	s.mux.HandleFunc("POST /api/team/{name}", s.handleSaveAgent)
	s.mux.HandleFunc("POST /api/team/{name}/reset", s.handleResetAgent)

	// What the work is for, and how it has actually been going.
	s.mux.HandleFunc("GET /api/goals", s.handleGoals)
	s.mux.HandleFunc("POST /api/goals", s.handleSaveGoal)
	s.mux.HandleFunc("POST /api/goals/{id}/work", s.handleWorkOnGoal)
	s.mux.HandleFunc("DELETE /api/goals/{id}", s.handleForgetGoal)
	s.mux.HandleFunc("GET /api/review", s.handleReview)

	// What the record of decisions actually says — read back at last.
	s.mux.HandleFunc("GET /api/habits", s.handleHabits)

	/*
	 * Which devices may reach this, and how one becomes one.
	 *
	 * Everything here except claiming a code is at-the-desk-only — see
	 * atTheDeskOnly in the guard. Pairing requires standing in front of this
	 * computer, and that is the whole of the security story.
	 */
	s.mux.HandleFunc("GET /api/paired", s.handlePaired)
	s.mux.HandleFunc("POST /api/pair/offer", s.handleOfferCode)
	s.mux.HandleFunc("POST /api/pair/stop", s.handleStopOffering)
	s.mux.HandleFunc("POST /api/pair/claim", s.handleClaim)
	s.mux.HandleFunc("DELETE /api/paired/{id}", s.handleUnpair)
	s.mux.HandleFunc("POST /api/reach", s.handleReach)

	// The phone companion (companion.go): the page of a paired phone kept
	// as an app, its microphone, its camera and its notices.
	s.mux.HandleFunc("POST /api/pair/app", s.handlePairApp)
	s.mux.HandleFunc("GET "+AuthorityPath, s.handleAuthorityFile)
	s.mux.HandleFunc("GET /api/phone", s.handlePhone)
	s.mux.HandleFunc("GET /api/phone/news", s.handlePhoneNews)
	s.mux.HandleFunc("POST /api/phone/heard", s.handlePhoneHeard)
	s.mux.HandleFunc("POST /api/phone/file", s.handlePhoneFile)
	s.mux.HandleFunc("POST /api/phone/notes", s.handlePhoneNotes)

	// Reaching it from outside the house, through a tunnel into your own
	// network rather than a door onto the internet.
	s.mux.HandleFunc("GET /api/tunnel", s.handleTunnel)
	s.mux.HandleFunc("POST /api/tunnel", s.handleTunnelSetup)
	s.mux.HandleFunc("POST /api/tunnel/run", s.handleTunnelRun)
	s.mux.HandleFunc("POST /api/tunnel/{id}", s.handleTunnelAdd)
	s.mux.HandleFunc("GET /api/tunnel/{id}/config", s.handleTunnelConfig)
	s.mux.HandleFunc("DELETE /api/tunnel/{id}", s.handleTunnelRemove)

	// The diary, which lives in this database rather than in an account.
	s.mux.HandleFunc("GET /api/diary", s.handleDiary)
	s.mux.HandleFunc("POST /api/diary", s.handleSaveEvent)
	s.mux.HandleFunc("DELETE /api/diary/{id}", s.handleCancelEvent)
	s.mux.HandleFunc("POST /api/diary/import", s.handleImportDiary)
	s.mux.HandleFunc("GET /api/diary/export", s.handleExportDiary)
	s.mux.HandleFunc("GET /api/reports/{name}", s.handleReport)
	s.mux.HandleFunc("GET /api/models", s.handleModels)
	/*
	 * Installing the missing pieces from inside the program.
	 *
	 * Setup could do this and the running program could not, so anything not
	 * chosen on the first day meant going back to setup — a screen for
	 * starting, not for changing your mind six weeks later.
	 */
	/*
	 * What is out of date, everywhere, in one answer.
	 *
	 * Each piece was checked somewhere and nothing asked the question once.
	 */
	s.mux.HandleFunc("GET /api/upkeep", s.handleUpkeep)

	// More tools (the groups that are off until asked for) and the local
	// count of calls by tool. See extras.go.
	s.mux.HandleFunc("GET /api/extras", s.handleExtras)
	s.mux.HandleFunc("POST /api/extras", s.handleExtraSet)

	// Profiles (1.6.0): several at once, each switching groups on. See profiles.go.
	s.mux.HandleFunc("GET /api/profiles", s.handleProfiles)
	s.mux.HandleFunc("GET /api/system", s.handleSystem)
	s.mux.HandleFunc("GET /api/preferences", s.handlePreferences)

	// PN Scripts Assistant Pro: the licence card under Settings. See pro.go.
	s.mux.HandleFunc("GET /api/pro", s.handlePro)
	s.mux.HandleFunc("POST /api/pro/open", s.handleProOpen)
	s.mux.HandleFunc("POST /api/pro/activate", s.handleProActivate)
	s.mux.HandleFunc("POST /api/pro/check", s.handleProCheck)
	s.mux.HandleFunc("POST /api/pro/remove", s.handleProRemove)

	// PN Scripts Assistant Business (2.0.0): the office this computer is
	// a seat of (business.go). One small read for anybody who reads
	// Settings; everything under the prefix is the window's, here.
	s.mux.HandleFunc("GET /api/business", s.handleBusiness)
	s.mux.HandleFunc("GET /api/business/office", s.handleBusinessOffice)
	s.mux.HandleFunc("POST /api/business/refresh", s.handleBusinessRefresh)
	s.mux.HandleFunc("POST /api/business/look", s.handleBusinessLook)
	s.mux.HandleFunc("POST /api/business/start", s.handleBusinessStart)
	s.mux.HandleFunc("POST /api/business/join", s.handleBusinessJoin)
	s.mux.HandleFunc("POST /api/business/leave", s.handleBusinessLeave)
	s.mux.HandleFunc("GET /api/business/joiners", s.handleBusinessJoiners)
	s.mux.HandleFunc("POST /api/business/accept", s.handleBusinessAccept)
	s.mux.HandleFunc("POST /api/business/decline", s.handleBusinessDecline)
	s.mux.HandleFunc("POST /api/business/seat/{what}", s.handleBusinessSeat)
	s.mux.HandleFunc("POST /api/business/rename", s.handleBusinessRename)
	s.mux.HandleFunc("POST /api/business/licence", s.handleBusinessLicence)
	s.mux.HandleFunc("POST /api/business/licence/check", s.handleBusinessLicenceCheck)
	s.mux.HandleFunc("POST /api/business/rules", s.handleBusinessRules)
	s.mux.HandleFunc("POST /api/business/approvals", s.handleBusinessApprovals)
	s.mux.HandleFunc("GET /api/business/library", s.handleBusinessLibrary)
	s.mux.HandleFunc("POST /api/business/library/publish", s.handleBusinessPublish)
	s.mux.HandleFunc("POST /api/business/library/remove", s.handleBusinessUnpublish)
	s.mux.HandleFunc("GET /api/business/requests", s.handleBusinessRequests)
	s.mux.HandleFunc("POST /api/business/requests/decide", s.handleBusinessDecide)
	s.mux.HandleFunc("GET /api/business/audit", s.handleBusinessAudit)
	s.mux.HandleFunc("GET /api/business/audit/export", s.handleBusinessAuditExport)
	s.mux.HandleFunc("POST /api/business/audit/save", s.handleBusinessAuditSave)
	s.mux.HandleFunc("POST /api/profiles", s.handleProfilesSet)
	s.mux.HandleFunc("POST /api/profiles/guide", s.handleGuideDone)
	s.mux.HandleFunc("GET /api/upkeep/use", s.handleToolUse)
	s.mux.HandleFunc("POST /api/upkeep/use/forget", s.handleToolUseForget)
	s.mux.HandleFunc("POST /api/upkeep/self", s.handleSelfUpdate)
	s.mux.HandleFunc("POST /api/upkeep/notice", s.handleUpdateNotice)

	s.mux.HandleFunc("GET /api/parts", s.handleParts)
	s.mux.HandleFunc("POST /api/parts/install", s.handleInstallPart)
	s.mux.HandleFunc("POST /api/parts/remove", s.handleRemovePart)
	s.mux.HandleFunc("GET /api/models/available", s.handleCatalogue)

	s.mux.HandleFunc("GET /api/updates", s.handleUpdates)
	s.mux.HandleFunc("GET /api/appearance", s.handleAppearance)
	s.mux.HandleFunc("POST /api/settings", s.handleSettings)
	s.mux.HandleFunc("POST /api/appearance", s.handleSetAppearance)
	s.mux.HandleFunc("POST /api/models/measure", s.handleModelMeasure)
	s.mux.HandleFunc("GET /api/models/tests", s.handleModelTests)
	s.mux.HandleFunc("POST /api/models/use", s.handleModelUse)
	s.mux.HandleFunc("POST /api/models/pull", s.handleModelPull)
	s.mux.HandleFunc("POST /api/models/pull/pause", s.handleModelPullPause)
	s.mux.HandleFunc("POST /api/models/pull/forget", s.handleModelPullForget)
	s.mux.HandleFunc("GET /api/pulls", s.handlePulls)

	// The models this computer still needs, and the one button (localmodel.go).
	s.mux.HandleFunc("GET /api/models/local", s.handleLocalModel)
	s.mux.HandleFunc("POST /api/models/local", s.handleGetLocalModel)
	s.mux.HandleFunc("POST /api/models/local/stop", s.handleStopLocalModel)
	s.mux.HandleFunc("POST /api/models/remove", s.handleRemoveModel)
	s.mux.HandleFunc("POST /api/models/embedding", s.handleEmbeddingUse)
	s.mux.HandleFunc("POST /api/turn", s.handleTurn)
	s.mux.HandleFunc("GET /api/greeting", s.handleGreeting)
	s.mux.HandleFunc("GET /api/voices", s.handleVoices)
	s.mux.HandleFunc("POST /api/voice", s.handleSetVoice)
	s.mux.HandleFunc("POST /api/voice/sex", s.handleVoiceSex)
	s.mux.HandleFunc("POST /api/language", s.handleSetLanguage)
	s.mux.HandleFunc("GET /health", s.handleHealth)
	s.mux.HandleFunc("GET /api/terms", s.handleTerms)
	s.mux.HandleFunc("POST /api/terms", s.handleAcceptTerms)

	s.mux.HandleFunc("GET /", s.handleRoot)

	return s
}

/*
 * Handler is the whole program behind one decision about who is asking.
 *
 * Guard wraps everything rather than being added route by route, because a
 * rule that has to be remembered on each of ninety routes is a rule that will
 * be missing from the ninety-first — and the ninety-first is the one that
 * returns somebody's memory.
 */
func (s *Server) Handler() http.Handler {
	if s.through == nil {
		// Who is asking first, then whether the terms are accepted. Around
		// both, the seal on an answer for whoever asked for one, so that
		// every refusal on the way is sealed like an answer.
		s.through = vouch.Sealing(s.answersKeyFor, s.Guard(s.untilAgreed(s.mux)))
	}

	return s.through
}

// fixedAnswersKey is set by this package's tests and by nothing else: a
// server made while it is set seals its answers with it (compare
// fixedDeskKey).
var fixedAnswersKey []byte

/*
 * Vouch gives the server the key it seals its answers with, for a program
 * on this computer that asks for the seal: "pn-scripts-assistant mcp"
 * passes nothing on without it (package vouch). The program reads the key
 * from its user's settings folder when it starts and calls this before it
 * serves; without it no answer is sealed, and the MCP server says it could
 * not tell who answered.
 */
func (s *Server) Vouch(key []byte) { s.answersKey = key }

/*
 * answersKeyFor is the key for a request from this computer to one of the
 * three routes "pn-scripts-assistant mcp" asks, and none for anything
 * else.
 *
 * From this computer only: the seal is for programs here, which can read
 * the same file, and a device elsewhere has no use for it. And for these
 * routes only, because a sealed answer is held in memory until it is
 * whole: a seal on every route would let any program here have the
 * stream of what the assistant is doing, or a large file, held for it
 * without end (found by the review of this change), and would seal for
 * whoever asked things nobody needs sealed.
 */
func (s *Server) answersKeyFor(r *http.Request) []byte {
	if !cameFromThisMachine(r.RemoteAddr) {
		return nil
	}

	switch r.Method + " " + r.URL.Path {
	case "GET /api/v1/version", "GET /api/terms", "POST /api/outside/ask":
		return s.answersKey
	}

	return nil
}

// Devices is which things may reach this brain, so the interface can show them
// and the guard can ask.
func (s *Server) Devices() *pair.Book { return s.paired }

// Listen binds the address, refusing anything that is not loopback.
//
// This is checked rather than documented because the failure is silent: a brain
// bound to 0.0.0.0 works perfectly for its owner while serving everything it
// knows to the network around it.
func Listen(addr string) (net.Listener, error) {
	return ListenFor(addr, false, nil)
}

/*
 * ListenFor opens the door as wide as it has been told to, and no wider.
 *
 * Three things must all be true before this binds anywhere but loopback, and
 * they are checked here rather than at the call site because this is the one
 * decision in the program that cannot be taken back: anything that reached the
 * machine while it was open stays reached, however quickly it is closed again.
 *
 * Somebody must have said so. There must be a certificate, because a token
 * sent in the clear across a network is a token somebody else has. And at
 * least one device must already be paired — opening a door for nobody is all
 * of the risk and none of the point, and it is what would happen if the
 * setting were turned on before anything was paired.
 *
 * The one caller that binds with nothing paired is the pairing door
 * (pairdoor.go): asked for in the window, for the life of one code, and
 * behind a guard that gives a device that is not paired the pairing page
 * and nothing else. Without it the first device could never be paired from
 * anywhere but this computer.
 */
func ListenFor(addr string, network bool, certificate *tls.Certificate) (net.Listener, error) {
	if certificate == nil {
		return ListenWith(addr, network, nil)
	}

	return ListenWith(addr, network, func() (*tls.Certificate, error) { return certificate, nil })
}

/*
 * ListenWith is ListenFor with the certificate asked for at every
 * greeting (pair.Keeper), so one made again while the program runs, when
 * the person makes this computer an authority for their phone, is the one
 * shown from then on.
 */
func ListenWith(addr string, network bool, certificate func() (*tls.Certificate, error)) (net.Listener, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, fmt.Errorf("address %q is not host:port: %w", addr, err)
	}

	if isLoopback(host) {
		return net.Listen("tcp", addr)
	}

	if !network {
		return nil, fmt.Errorf(
			"refusing to listen on %q: this assistant answers only on the computer it "+
				"runs on. Turn on reaching it from your network first, in Devices", addr,
		)
	}

	if certificate == nil {
		return nil, fmt.Errorf(
			"refusing to listen on %q without a certificate: a token sent in the clear "+
				"across a network is a token somebody else has", addr,
		)
	}

	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}

	return tls.NewListener(listener, &tls.Config{
		GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) { return certificate() },
		MinVersion:     tls.VersionTLS12,
	}), nil
}

func isLoopback(host string) bool {
	// An empty host is not "unspecified, therefore harmless" — in ":8790" it
	// means every interface, which is precisely the case this refuses. Treating
	// it as loopback made the guard pass the one address most likely to be
	// typed by somebody who wanted a shortcut.
	if host == "" {
		return false
	}

	if strings.EqualFold(host, "localhost") {
		return true
	}

	ip := net.ParseIP(host)

	return ip != nil && ip.IsLoopback()
}

// Serve runs until the context is cancelled.
/*
 * Serve runs until the context is cancelled, on every listener it is given.
 *
 * More than one, because loopback and the network want different things. A
 * request that never leaves this computer cannot be read by anything, so plain
 * HTTP on loopback is correct and is what the window has always used; a
 * request crossing a network must be encrypted or the token in it belongs to
 * whoever is listening. Wrapping one listener in TLS for both meant the local
 * window stopped working the moment somebody opened the door — which they
 * would have discovered by their assistant going blank.
 */
func (s *Server) Serve(ctx context.Context, listeners ...net.Listener) error {
	srv := &http.Server{
		/*
		 * Handler, not mux. The difference is the whole door.
		 *
		 * This said s.mux, which served every route with no check at all —
		 * correct for as long as the listener could only be loopback, and a
		 * hole the moment it could not. Nothing else in the program was wrong:
		 * the guard existed, was tested, and was simply never in the path.
		 *
		 * Which is the argument for wrapping once at the top rather than
		 * checking per route, made against itself: there is exactly one line
		 * that can be wrong, and it was.
		 */
		Handler: s.Handler(),
		// A reply waits on a language model. On a machine without a GPU a single
		// answer can take longer than a minute on its own, so a write timeout
		// tuned for ordinary web traffic would cut off correct answers.
		ReadHeaderTimeout: 10 * time.Second,
		WriteTimeout:      15 * time.Minute,
		IdleTimeout:       2 * time.Minute,
	}

	go func() {
		<-ctx.Done()

		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		srv.Shutdown(shutdown)
	}()

	if len(listeners) == 0 {
		return fmt.Errorf("nothing to listen on")
	}

	// Started open to the network: the second listener is that, and no
	// door is opened beside it. Whatever door this run opens is shut
	// with the rest (pairdoor.go).
	if len(listeners) > 1 {
		s.servesTheNetwork()
	}

	go func() {
		<-ctx.Done()

		s.shutDoor()
	}()

	// A runtime from before an update, replaced while the page loads, and the
	// voices an older release installed, which this one withdrew. Both come
	// over the network, so both wait for the terms.
	s.brain.WhenAgreed(func(context.Context) {
		go s.refreshVoiceprint(ctx)
		go s.refreshVoices(ctx)
	})

	/*
	 * The extra ones in the background, the first on this goroutine.
	 *
	 * Shutdown closes all of them, so whichever returns first ends the rest.
	 * An error on a secondary listener is reported and not fatal: losing the
	 * network is a reason to say so, not a reason to take somebody's assistant
	 * away from them at their own desk.
	 */
	for _, extra := range listeners[1:] {
		go func(ln net.Listener) {
			if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
				s.log.Warn("stopped answering on one address", "where", ln.Addr(), "error", err)
			}
		}(extra)
	}

	if err := srv.Serve(listeners[0]); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}

	return nil
}

/* ---------- handlers ---------- */

func (s *Server) handleChat(w http.ResponseWriter, r *http.Request) {
	// This one waits on a model, and the server's own deadline is about
	// connections. See thinking.go.
	letItThink(w)

	var req brain.ChatRequest

	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		fail(w, http.StatusBadRequest, "That message could not be read: "+err.Error())

		return
	}

	/*
	 * A typed turn has no silence to wait out and no words to make out, so its
	 * clock starts here.
	 *
	 * A spoken one started when the microphone closed, which is several
	 * seconds earlier and two stages back; calling Begin again here would
	 * throw those away and report every spoken turn as fast.
	 */
	if !req.Spoken {
		pace.Begin(false, time.Now())
		pace.Transcribed(len(strings.Fields(req.Message)))
	}

	reply, err := s.brain.Chat(r.Context(), req)

	pace.Finish()

	if err != nil {
		// The message is shown to a person, so it has to say what happened
		// rather than "internal error".
		fail(w, http.StatusBadRequest, err.Error())

		return
	}

	/*
	 * And said out loud, unless somebody turned that off.
	 *
	 * Answers used to be spoken only for turns that arrived by voice, so a
	 * question typed into the box was answered in silence — reasonable for a
	 * chat window, wrong for this. On a machine where an answer takes a
	 * minute, the point of a voice is that you can be doing something else
	 * while it works, and having to come back and look is most of the cost.
	 *
	 * Here rather than in the page, so it holds for every way of asking. Not
	 * waited on: the answer is already written and the reader should not be
	 * held while it is read.
	 */
	/*
	 * Typed turns only. A spoken one is already looked after.
	 *
	 * The page speaks a voice turn itself when the answer arrives unsaid —
	 * which happens whenever a tool was used, because those cannot be streamed
	 * sentence by sentence. Speaking here as well would read the whole answer
	 * twice to somebody who is listening to it, and being told everything
	 * twice is worse than not being told at all.
	 */
	/*
	 * And it decides what of the answer is worth hearing, rather than reading
	 * all of it out.
	 *
	 * A written answer has headings, bullet points, file paths and code in
	 * it. Read aloud, those come out as "hash hash what it found, star, slash
	 * media slash alex slash" — so nobody listens to the end, so the voice
	 * gets turned off, so it cannot say the one thing that was worth hearing
	 * either. An answer that is nothing but code is not spoken at all: it is
	 * on the screen being read, and saying it aloud is worse than silence.
	 */
	if s.brain.Cfg.AlwaysSpeak && !req.Spoken && !reply.AlreadySpoken {
		if spoken, worth := speech.WorthSaying(reply.Reply); worth {
			go func(text string) {
				if err := speech.SpeakAndWait(context.Background(), text); err != nil {
					s.log.Debug("could not read the answer aloud", "error", err)
				}
			}(spoken)
		}
	}

	ok(w, reply)
}

// handleRoot serves the interface, and only for the exact root path: Go's
// "GET /" pattern also matches every unclaimed path, so anything else is an
// asset request or a genuine miss.
func (s *Server) handleRoot(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/" {
		s.renderIndex(w, r)

		return
	}

	s.assets.ServeHTTP(w, r)
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	facts, err := s.brain.DB.CountFacts()
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())

		return
	}

	categories, _ := s.brain.DB.FactsByCategory()
	pending, _ := s.brain.DB.CountPendingLessons()
	conversations, _ := s.brain.DB.CountConversations()

	out := map[string]any{
		"name":  s.brain.Cfg.Name,
		"owner": s.brain.Cfg.Owner,
		// What it is waiting to hear, when it is waiting for anything. Shown in
		// the interface, because a brain that only answers to a word must say
		// which word — otherwise somebody whose word is not being transcribed
		// has no way to find out why nothing is happening.
		"wake_word":     s.brain.Cfg.WakeWord,
		"first_run":     s.brain.Cfg.New,
		"only_me":       s.brain.Cfg.OnlyMe,
		"voice_match":   s.brain.Cfg.VoiceMatch,
		"cancel_room":   s.brain.Cfg.CancelRoom,
		"keep_quiet":    s.brain.Cfg.KeepQuiet,
		"rerouting":     speech.Rerouting(),
		"always_name":   s.brain.Cfg.AlwaysName,
		"auto_model":    s.brain.Cfg.AutoModel,
		"goal_mode":     s.brain.Cfg.GoalMode,
		"quiet_hours":   s.brain.QuietHours(),
		"always_speak":  s.brain.Cfg.AlwaysSpeak,
		"always_listen": s.brain.Cfg.AlwaysListen,
		"models":        modelRoles(s.brain),
		"provider":      s.brain.Cfg.DefaultProvider,
		// The model actually in use, not the setting. They differ whenever
		// nobody has chosen one, which is the ordinary case — and showing the
		// setting meant the interface named a model the brain was not using.
		"model":   workModel(s.brain),
		"privacy": s.brain.Mode().Describe(),
		// Whether the office is why the mode in force is private (2.0.0).
		"privacy_by_office": s.brain.OfficeKeepsPrivate(),
		"providers":         s.brain.Router.Availabilities(r.Context()),
		"capabilities":      s.brain.Capabilities(),
		"storage":           s.brain.Storage(),
		"memory": map[string]any{
			"facts":           facts,
			"categories":      categories,
			"pending_lessons": pending,
			"conversations":   conversations,
		},
	}

	/*
	 * In an office (2.0.0): what waits, each count under its own name, for
	 * the number beside "Business". Two numbers and nothing else of the
	 * office; a computer in none is sent nothing.
	 */
	if others, forMe, in := s.brain.OfficeWaits(); in {
		out["office"] = map[string]any{"waiting_for_others": others, "waiting_for_me": forMe}
	}

	ok(w, out)
}

// handleApprovals lists actions waiting for a person to allow them.
func (s *Server) handleApprovals(w http.ResponseWriter, r *http.Request) {
	// With the program each is about, so a card can offer "Always for
	// <program>" and say when other programs are stopped.
	pending, err := s.brain.ApprovalCards()
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())

		return
	}

	/*
	 * A device elsewhere is told which cards it cannot answer, so its page
	 * shows a line where the buttons would be instead of buttons that can
	 * only be refused (review of the window's key, 20.11.2026, note 2),
	 * and is not offered "Always for <program>", which is the window's.
	 */
	if !s.whoIsAsking(r).Here {
		for i := range pending {
			pending[i].ForADeviceElsewhere()
		}
	}

	// A bare array, because that is what the interface expects to count.
	ok(w, pending)
}

// handleDecision records an approval or denial and carries out what was allowed.
func (s *Server) handleDecision(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		fail(w, http.StatusBadRequest, "That is not an action id.")

		return
	}

	decision := r.PathValue("decision")

	/*
	 * What another program asked for is answered at this computer.
	 *
	 * A paired device with every right answers the assistant's own cards.
	 * A card another program put here (its permission questions among
	 * them) belongs where that program runs, in the window that holds the
	 * key: otherwise pairing would be the way round it.
	 */
	if !s.whoIsAsking(r).Here {
		waiting, err := s.brain.DB.Invocation(id)

		/*
		 * A card that cannot be read cannot be told apart, so it is not
		 * answered from elsewhere at all (found by the review of the
		 * window's key, 20.11.2026): before, the answer went on to Decide
		 * and was stopped only because Decide failed on the same error.
		 */
		if err != nil {
			fail(w, http.StatusInternalServerError,
				"That card could not be read, so it was not answered: "+err.Error())

			return
		}

		if waiting != nil && brain.AnsweredAtTheComputerOnly(*waiting) {
			atTheComputer(w)

			return
		}

		/*
		 * A hire on a card is the same yes as the button that confirms
		 * one (handleConfirmHire): it takes somebody new on for good,
		 * with tools of their own, so it is approved in the window (ADR
		 * 0009, decision 11). Rejecting it takes nobody on, and stays a
		 * device's.
		 */
		if waiting != nil && waiting.Tool == "confirm_hire" && decision != "deny" && decision != "reject" {
			s.windowWidens(w, r)

			return
		}
	}

	/*
	 * Both words for the same thing.
	 *
	 * The page said "reject" and this accepted only "deny", so the Reject
	 * button answered 400 and rejected nothing: the action stayed in the
	 * queue, and the only sign was an error message where a confirmation
	 * should have been. Taking either word costs nothing and means a page
	 * somebody has not reloaded still works.
	 */
	if decision == "reject" {
		decision = "deny"
	}

	/*
	 * "Always for <program>": that program's card gets Always for this
	 * use and version, then the call is approved. Refused with nothing
	 * written when it would not stand for what was asked.
	 */
	// Answered on a paired device (the guard let only one with every right
	// through): the record says where it was given, however it was given.
	ctx := r.Context()
	if !s.whoIsAsking(r).Here {
		ctx = brain.OnADevice(ctx)
	}

	if decision == "always-program" {
		/*
		 * A standing yes for a program is the window's own, like the same
		 * answer on the program's card (/api/programs/permit; ADR 0009,
		 * decision 9). From this computer the guard asked for the key
		 * already; a device elsewhere, which answers the assistant's own
		 * cards with every right, approves this once and no more. Nothing
		 * is decided: the card still waits.
		 */
		if !s.whoIsAsking(r).Here {
			alwaysAtTheComputer(w)

			return
		}

		invocation, err := s.brain.AlwaysForProgram(ctx, id)

		switch {
		case errors.Is(err, brain.ErrNoSuchQuestion):
			fail(w, http.StatusNotFound, err.Error())
		case invocation.Status == store.InvocationPending && err != nil:
			// Nothing was decided: the question still waits for Approve.
			fail(w, http.StatusConflict, err.Error())
		case err != nil:
			ok(w, map[string]any{"invocation": invocation, "error": err.Error()})
		default:
			ok(w, map[string]any{"invocation": invocation})
		}

		return
	}

	if decision != "approve" && decision != "deny" {
		fail(w, http.StatusBadRequest, `The decision must be "approve", "deny" or "always-program".`)

		return
	}

	invocation, execErr := s.brain.Decide(ctx, id, decision == "approve")

	// An action that ran and failed is still a completed decision, so the
	// outcome is reported rather than turned into an HTTP error — the person
	// needs to see what happened, not a status code.
	body := map[string]any{"invocation": invocation}

	if execErr != nil {
		body["error"] = execErr.Error()
	}

	ok(w, body)
}

// handleLessons lists what the brain proposes to remember but has not been
// allowed to. These are model inferences, which nothing can verify — the whole
// reason they wait for a person rather than promoting themselves.
func (s *Server) handleLessons(w http.ResponseWriter, r *http.Request) {
	// What another program told is listed first: it is decided here and
	// nowhere else, and must not wait unseen behind a long list.
	lessons, err := s.brain.LessonsToDecide(100)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())

		return
	}

	type shown struct {
		store.Lesson
		ContentBG string `json:"content_bg,omitempty"`
	}

	out := make([]shown, 0, len(lessons))
	for _, l := range lessons {
		out = append(out, shown{l, learning.InBulgarian(strings.TrimPrefix(l.Source, store.CorrectedFrom), l.Content)})
	}

	ok(w, out)
}

// handleLessonDecision accepts or rejects a proposed lesson.
func (s *Server) handleLessonDecision(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		fail(w, http.StatusBadRequest, "That is not a lesson id.")

		return
	}

	decision := r.PathValue("decision")

	if decision != "accept" && decision != "reject" {
		fail(w, http.StatusBadRequest, `The decision must be "accept" or "reject".`)

		return
	}

	/*
	 * Something another program told the assistant to remember is accepted
	 * in the assistant's own window and nowhere else: a program here that
	 * could post the yes would be telling the assistant what to believe
	 * about its person. So such a card takes the window's key (desk.go),
	 * and a device elsewhere is told where it is answered.
	 */
	decide := s.brain.DecideLesson

	if lesson, err := s.brain.DB.Lesson(id); err == nil && lesson != nil && brain.ToldByAnotherProgram(*lesson) {
		if !s.whoIsAsking(r).Here {
			atTheComputer(w)

			return
		}

		if !s.desk.holds(r.Header.Get(DeskHeader)) {
			notTheWindow(w)

			return
		}

		decide = s.brain.DecideLessonInTheWindow
	}

	result, err := decide(r.Context(), id, decision == "accept")
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())

		return
	}

	ok(w, result)
}

func (s *Server) handleMemoryMap(w http.ResponseWriter, r *http.Request) {
	m, err := s.brain.DB.BuildMap()
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())

		return
	}

	for i := range m.Nodes {
		m.Nodes[i].LabelBG = store.Labelled(learning.InBulgarian(m.Nodes[i].From, m.Nodes[i].Said))
	}

	ok(w, m)
}

func (s *Server) handleKnowledge(w http.ResponseWriter, r *http.Request) {
	limit := 50

	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 500 {
			limit = n
		}
	}

	facts, err := s.brain.DB.RecentFacts(limit)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())

		return
	}

	/*
	 * And what it has stopped believing, beside what it believes.
	 *
	 * The other half of getting sharper, and the half nothing used to report:
	 * a memory that only ever grows cannot correct itself, so a count of what
	 * has been replaced or retired is the only visible sign that it can.
	 */
	superseded, retired, err := s.brain.DB.CountRetired()
	if err != nil {
		s.log.Warn("could not count what has been unlearned", "error", err)
	}

	ok(w, map[string]any{
		"facts":      facts,
		"superseded": superseded,
		"retired":    retired,
	})
}

func (s *Server) handleActivity(w http.ResponseWriter, r *http.Request) {
	items, err := s.brain.DB.RecentActivity(25)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())

		return
	}

	ok(w, map[string]any{"activity": items})
}

/*
 * handleRenameConversation gives a thread the name somebody chose for it.
 *
 * Titles come from the opening message, which is a fair guess and often a poor
 * name — a conversation that began "can you hear me" is not about that, and a
 * list of twenty such is unsearchable.
 */
func (s *Server) handleRenameConversation(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		fail(w, http.StatusBadRequest, "Which conversation?")

		return
	}

	var body struct {
		Title string `json:"title"`
	}

	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "What should it be called?")

		return
	}

	if err := s.brain.DB.RenameConversation(id, body.Title); err != nil {
		fail(w, http.StatusBadRequest, err.Error())

		return
	}

	ok(w, map[string]any{"id": id, "title": strings.TrimSpace(body.Title)})
}

/*
 * handleDeleteConversation removes a thread and everything said in it.
 *
 * What the brain learned from it stays. A lesson drawn from a conversation is
 * knowledge in its own right by the time it exists, and losing it because the
 * transcript was tidied away would make this a much larger act than it looks.
 */
func (s *Server) handleDeleteConversation(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		fail(w, http.StatusBadRequest, "Which conversation?")

		return
	}

	if err := s.brain.DB.DeleteConversation(id); err != nil {
		fail(w, http.StatusNotFound, err.Error())

		return
	}

	ok(w, map[string]any{"deleted": id})
}

func (s *Server) handleLatestConversation(w http.ResponseWriter, r *http.Request) {
	c, err := s.brain.DB.LatestConversation()
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())

		return
	}

	if c == nil {
		ok(w, map[string]any{"conversation": nil, "messages": []any{}})

		return
	}

	history, err := s.brain.DB.History(c.ID)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())

		return
	}

	for i := range history {
		history[i].Sources = cite.InBulgarian(history[i].Sources)
	}

	// The system prompt is machinery, not conversation; showing it would put
	// the assistant's own instructions in the transcript.
	visible := make([]any, 0, len(history))

	for _, m := range history {
		if m.Role == "system" {
			continue
		}

		visible = append(visible, m)
	}

	/*
	 * The id at the top level, beside the messages.
	 *
	 * It was only ever inside "conversation", and the page reads convo.id —
	 * so the guard that checks a conversation was found never passed, and the
	 * transcript was left empty after every reload. Everything else worked:
	 * the messages were stored, the history panel listed them, and the one
	 * place somebody actually looks showed nothing but the greeting.
	 */
	// Where it is kept, for the page to send back with it (review 21.2).
	ok(w, map[string]any{
		"conversation": c,
		"id":           c.ID,
		"messages":     visible,
		"kept_in":      s.brain.BrainMark(),
	})
}

// handleDrives lists where the brain could live.
//
// Read-only on purpose. Moving is not exposed over HTTP: it copies gigabytes,
// deletes the original, and must happen while nothing is writing to the
// database — none of which belongs behind a request that can be retried,
// cancelled by a closed window, or fired twice by an impatient click.
func (s *Server) handleDrives(w http.ResponseWriter, r *http.Request) {
	drives, err := storage.Drives(s.brain.Root)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())

		return
	}

	// And whether the drive is still there at all, which the numbers above
	// cannot say: a vanished drive reports nothing rather than reporting zero.
	gone, since := s.brain.DriveGone()

	ok(w, map[string]any{
		"current":    s.brain.Root,
		"drives":     drives,
		"storage":    s.brain.Storage(),
		"drive_gone": gone,
		"gone_since": since,
		"how":        "Run 'pn-scripts-assistant move <folder>' to relocate the brain. It verifies every byte before removing the original.",
	})
}

// handleSpeak reads a reply aloud through a local engine.
//
// Safe and ungated: it plays sound on the computer the assistant runs on.
// A paired device that asks is heard there, not on the device, and its page
// says so (answer.js). Nothing leaves, and nothing changes.
func (s *Server) handleSpeak(w http.ResponseWriter, r *http.Request) {
	// Speaking a long answer aloud, with Wait set, outlasts an ordinary
	// deadline too. See thinking.go.
	letItThink(w)

	var body struct {
		Text string `json:"text"`

		// Wait holds the response until the voice has finished. Conversation
		// mode needs it: on speakers the microphone hears the brain, so
		// listening must not resume while it is still talking.
		Wait bool `json:"wait"`

		/*
		 * Unprompted marks something said on the brain's own initiative.
		 *
		 * Those are spoken under the room rather than over it. Asked for a
		 * lower voice, somebody almost never means lower for everything: they
		 * mean a greeting should not arrive at the level of an answer they
		 * just asked for.
		 */
		Unprompted bool `json:"unprompted"`
	}

	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "Nothing to say.")

		return
	}

	// A written answer cites its sources by number; heard, "[2]" is noise.
	body.Text = cite.Strip(body.Text)

	speak := speech.Speak
	if body.Wait {
		speak = speech.SpeakAndWait
	}

	ctx := r.Context()

	if body.Unprompted {
		ctx = speech.Unasked(ctx)
	}

	cutsBefore := speech.Interrupts()
	err := speak(ctx, body.Text)

	said, problem := spoken(body.Text, err, speech.Interrupts() != cutsBefore, speech.Silent())
	if problem != "" {
		fail(w, http.StatusBadRequest, problem)

		return
	}

	ok(w, said)
}

/*
 * spoken is what the speak route answers after an utterance, so a press on
 * "Read aloud" under an answer never ends in silence without a reason
 * (answer.js):
 *
 *   silent   the program was started to make no sound: it took the words
 *            and said nothing
 *   stopped  the voice was stopped while this was being said (the Stop
 *            button, somebody cutting in). The player then ends with an
 *            error of its own ("signal: killed"), which is not a fault and
 *            is not reported as one
 *   cut      the text is longer than one utterance: only its beginning was
 *            said
 *   nothing  there was nothing in it a voice can say (only code, say)
 *
 * problem is the error to refuse with, empty when there is none.
 */
func spoken(text string, err error, stopped, silent bool) (said map[string]any, problem string) {
	if err != nil && !stopped {
		return nil, err.Error()
	}

	said = map[string]any{"speaking": true, "silent": silent}

	if stopped {
		said["stopped"] = true
	}

	if speech.Readable(text) == "" {
		said["nothing"] = true
	} else if speech.CutShort(text) {
		said["cut"] = true
	}

	return said, ""
}

// handleListen records from the microphone and returns what was said.
//
// It does not send the result anywhere: the transcript comes back to the
// interface, which puts it in the input box for a person to read before it is
// asked. A recogniser that mishears "delete the backups" should not have that
// go straight to a brain with tools.
func (s *Server) handleListen(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Seconds int    `json:"seconds"`
		Device  string `json:"device"`
	}

	json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body)

	if body.Seconds <= 0 {
		body.Seconds = 6
	}

	heard, err := speech.Listen(r.Context(), body.Seconds, body.Device)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())

		return
	}

	ok(w, heard)
}

// handleSetLanguage fixes which language is being spoken.
func (s *Server) handleSetLanguage(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code string `json:"code"`
	}

	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "That is not a language.")

		return
	}

	speech.SetLanguage(body.Code)

	_, _ = s.brain.ChangeConfig(func(cfg *config.Config) { cfg.Language = body.Code })

	ok(w, map[string]any{"language": body.Code})
}

// handleMicrophones lists the inputs, so a person can pick the one they are
// actually speaking into rather than trusting the system default — which on
// this machine is an empty analog jack.
// listenForTurn is speech.ListenForTurn; a variable so a test can say what
// was heard without a microphone.
var listenForTurn = speech.ListenForTurn

// handleTurn listens until the speaker stops, rather than for a fixed time.
//
// This is what conversation mode calls. It blocks for as long as somebody is
// talking, which is why the server's write timeout is generous — a turn plus a
// reply is minutes on a CPU.
func (s *Server) handleTurn(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Device string `json:"device"`

		// Engaged is whether the brain is already in a conversation, in which
		// case anything said counts. Having to say the name before every
		// sentence is not a conversation.
		Engaged bool `json:"engaged"`

		/*
		 * Interrupting is the page listening over the top of work already
		 * running.
		 *
		 * Anything said then is meant for the brain: it is mid-answer and the
		 * person it is answering has started talking. The name is not asked
		 * for, because being made to say a name before you can interrupt is
		 * being made to wait your turn by the thing that is meant to be
		 * waiting for you.
		 */
		Interrupting bool `json:"interrupting"`
	}

	json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body)

	/*
	 * Whether this recording was meant for the brain, as far as can be known
	 * before the words are made out.
	 *
	 * Engaged is a conversation already under way and Interrupting is somebody
	 * talking over an answer; in both, a person is waiting on this and the
	 * program should say what it is doing. Otherwise the microphone is open on
	 * a room, and everything it catches — a cough, a door, a line of a film —
	 * is transcribed only to find out whether the name was said. Announcing
	 * that is what had the brain saying "I am making out what you said" at
	 * every sound in the house.
	 */
	meantForIt := body.Engaged || body.Interrupting

	heard, err := listenForTurn(r.Context(), body.Device, meantForIt)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())

		return
	}

	/*
	 * Was that meant for the brain?
	 *
	 * Decided here rather than in the page, because the page would have to be
	 * told the name and how to match it, and there would then be two places
	 * that both had to agree about what counts as being addressed.
	 *
	 * Until it has been addressed the brain hears the room and does nothing
	 * with it — a television, somebody else talking, or its own voice coming
	 * back off the speakers. Every one of those used to become a turn.
	 */
	/*
	 * And whose voice it was, when the brain has been taught one.
	 *
	 * Asked before the transcript is judged, because it answers a question
	 * none of the other tests can: the name tells being spoken to from being
	 * in a room, and the modulation test tells a voice from a fan, but neither
	 * can tell one person from another. A television says the name as readily
	 * as anybody.
	 */
	whose := s.whoseVoice(heard.Samples)

	addressed, ends := s.decide(heard.Text, body.Engaged, body.Interrupting)

	/*
	 * Somebody else's voice is heard and not acted on, and with "answer only
	 * me" on, neither is a voice that could not be recognised (onlyMeRefuses).
	 *
	 * Kept in the record of what was overheard rather than dropped, because
	 * "it ignored me" and "it never heard me" look identical from a chair and
	 * the panel that shows this is the only way to tell them apart.
	 */
	refused := s.onlyMeRefuses(whose)
	if refused.Text != "" {
		addressed.Addressed = false
	}

	acted := addressed.Addressed && !ends

	turn := Overheard{
		At:          time.Now(),
		Text:        heard.Text,
		Addressed:   acted,
		HeardSpeech: heard.HeardSpeech,
		PeakRMS:     heard.PeakRMS,
		NoiseFloor:  heard.NoiseFloor,
		Threshold:   heard.Threshold,
		SpokeForMS:  heard.SpokeForMS,
	}

	turn.Why, turn.WhyKey, turn.WhyVars = why(turn, acted, strings.TrimSpace(s.brain.Cfg.WakeWord))

	turn.Voice = whose.Alike
	turn.KnownVoice = whose.Judged

	// And what this machine was playing while it listened, which is usually
	// the answer when the voice is not the owner's.
	turn.MachinePlaying, turn.Playing = speech.PlayingItself(r.Context())

	if whose.Judged {
		turn.Owner = whose.Owner
	}

	if refused.Text != "" && heard.Text != "" {
		turn.Why, turn.WhyKey, turn.WhyVars = refused.Text, refused.Key, refused.Vars
	}

	s.heard.add(turn)

	answer := map[string]any{
		"transcript": addressed.Text,
		"heard":      heard.Text,
		"addressed":  acted,
		"ends":       ends,
		"advice":     heard.Advice,
		"level":      heard.Level,
		"name":       s.brain.Cfg.WakeWord,

		// Names in this turn that nothing here has met, so the page can have
		// one read back before it is acted on. Being nearly right about a
		// name is no use — a domain one letter out is somebody else's site —
		// and the recogniser gives no sign when it has guessed.
		"unfamiliar": heard.Unfamiliar,
	}

	// Why it was not acted on when "answer only me" decided it, so the page
	// can say so rather than look as if nothing was heard.
	for field, value := range refused.fields() {
		answer[field] = value
	}

	ok(w, answer)
}

// handleHeard reports what the microphone recently made of the room.
//
// The answer to "I said its name and nothing happened", which is otherwise
// unanswerable: the transcript and the levels say which of the several
// different silences it was.
func (s *Server) handleHeard(w http.ResponseWriter, r *http.Request) {
	ok(w, map[string]any{
		"turns":     s.heard.recent(),
		"wake_word": s.brain.Cfg.WakeWord,
		"names":     wake.Names(s.brain.Cfg.WakeWord),
	})
}

// handlePresent brings the window forward, for a second copy that has just
// been started and is about to exit.
func (s *Server) handlePresent(w http.ResponseWriter, r *http.Request) {
	if s.present == nil {
		fail(w, http.StatusNotImplemented, "This brain has no window to bring forward.")

		return
	}

	s.present()

	ok(w, map[string]any{"presented": true})
}

/*
 * decide works out whether a transcript was meant for the brain.
 *
 * Separate from the handler because the handler needs a microphone and a room,
 * and this needs neither — and because it is the rule that decides whether a
 * television gets answered, which is worth being able to state a test about.
 *
 * claimed is the page saying it is still in a conversation. It is a claim
 * rather than a fact: when the name is required every time, it buys nothing.
 * Refused here rather than trusted, because one place has to be able to say no.
 */
func (s *Server) decide(text string, claimed, interrupting bool) (wake.Heard, bool) {
	/*
	 * Interrupting does not need the name.
	 *
	 * The name is what separates being spoken to from being in the same room
	 * as a television, and it earns that everywhere except here: this is the
	 * brain already talking or already working, and the person it is working
	 * for has started speaking. There is nothing to disambiguate. Somebody
	 * who says "no, not that" while an answer is running is interrupting, and
	 * making them say a name first is making them wait to be allowed to.
	 *
	 * What still has to hold is that it was speech at all — the recording has
	 * already passed the test that separates a voice from a fan, which is the
	 * test that matters in a room with a machine in it.
	 */
	if interrupting {
		text = strings.TrimSpace(text)

		if text == "" {
			return wake.Heard{}, false
		}

		return wake.Heard{Addressed: true, Text: text}, wake.Ends(text)
	}

	engaged := claimed && !s.brain.Cfg.AlwaysName

	heard := wake.Listen(text, s.brain.Cfg.WakeWord, engaged)

	// Saying thank you is how a person leaves a conversation, so it is how
	// this one ends too — otherwise the rest of the minute belongs to whoever
	// they turned to speak to next.
	ends := engaged && strings.TrimSpace(s.brain.Cfg.WakeWord) != "" && wake.Ends(text)

	return heard, ends
}

// handleDesktopStatus reports whether the brain is in the applications menu.
func (s *Server) handleDesktopStatus(w http.ResponseWriter, r *http.Request) {
	entry, _ := desktop.Where()

	// Installed by the package is a different situation from installed by
	// this program: the page must not offer to take away a file that belongs
	// to apt, and it would fail if it tried.
	packaged := desktop.SystemWide()

	if packaged != "" {
		entry = packaged
	}

	ok(w, map[string]any{
		"installed": desktop.Installed(),
		"entry":     entry,
		"packaged":  packaged != "",
	})
}

/*
 * handleDesktop puts the brain in the applications menu, or takes it out.
 *
 * Here rather than only in the command line because of the promise the rest of
 * this program makes: everything works from inside it, and a terminal is for
 * people who want one. "Open a shell and write a .desktop file" is exactly the
 * kind of instruction that ends with somebody not having the program in their
 * menu.
 */
/*
 * handleSetup opens setup on a brain that is already running.
 *
 * The wizard only ever appeared on a machine that was missing something, so
 * the drive, the model and the keys were decisions you could revisit only by
 * breaking the machine first or by finding a terminal. Neither is a way to run
 * a program.
 *
 * Its own process, deliberately. Setup exists precisely for the case where
 * what the brain needs is absent, so it cannot be served by the brain — and it
 * carries its own window and its own little server to stay true whether the
 * brain is running or not. Started here, that same wizard opens next to the
 * window that asked for it.
 *
 * The setup path does not go through the already-running guard, which refuses
 * a second copy on one data root and brings the first to the front instead —
 * so this opens setup rather than merely raising this window.
 */
func (s *Server) handleSetup(w http.ResponseWriter, r *http.Request) {
	self, err := os.Executable()
	if err != nil {
		fail(w, http.StatusInternalServerError,
			"could not find this program on disk: "+err.Error())

		return
	}

	cmd := exec.Command(self, "setup")

	// Released rather than waited on: setup lives as long as somebody is
	// reading it, which is far longer than this request.
	if err := cmd.Start(); err != nil {
		fail(w, http.StatusInternalServerError, "could not open setup: "+err.Error())

		return
	}

	go func() { _ = cmd.Wait() }()

	ok(w, map[string]any{"started": true})
}

func (s *Server) handleDesktop(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Remove bool `json:"remove"`
	}

	json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body)

	if body.Remove {
		if entry := desktop.SystemWide(); entry != "" {
			fail(w, http.StatusConflict, "this entry was installed with the package ("+entry+
				"); remove it with: sudo apt remove pn-scripts-assistant")

			return
		}

		if err := desktop.Remove(); err != nil {
			fail(w, http.StatusInternalServerError, err.Error())

			return
		}

		ok(w, map[string]any{"installed": false})

		return
	}

	entry, err := desktop.Install(s.brain.Cfg.Name)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())

		return
	}

	ok(w, map[string]any{"installed": true, "entry": entry})
}

/*
 * handleMailStatus reports the mailbox without ever reporting the password.
 *
 * has_password rather than the password itself. A page that echoed it back
 * would put it in the page source, in the accessibility tree, and in every
 * screenshot of this window — including the ones this program can now take of
 * its own screen.
 */
func (s *Server) handleMailStatus(w http.ResponseWriter, r *http.Request) {
	cfg := s.brain.Settings()

	ok(w, map[string]any{
		"user":         cfg.MailUser,
		"host":         cfg.MailHost,
		"smtp":         cfg.SMTPHost,
		"has_password": cfg.MailPassword != "",
		"configured":   cfg.MailHost != "" && cfg.MailUser != "" && cfg.MailPassword != "",
	})
}

// handleMail saves the mailbox its owner typed in.
func (s *Server) handleMail(w http.ResponseWriter, r *http.Request) {
	var body struct {
		User     string `json:"user"`
		Password string `json:"password"`
		Host     string `json:"host"`
		SMTP     string `json:"smtp"`
	}

	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<13)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "Those are not mailbox settings.")

		return
	}

	user, host, smtp := strings.TrimSpace(body.User), strings.TrimSpace(body.Host), strings.TrimSpace(body.SMTP)

	/*
	 * A saved password belongs to the account and the servers it was typed for.
	 *
	 * Blank means keep it — the form never shows it — but only while the
	 * account and both servers stay what they were. Otherwise changing the host
	 * alone would hand the owner's password, at the next mail check, to
	 * whichever server was typed in, and nobody would have typed it for that
	 * server.
	 */
	errOtherAccount := errors.New("the saved password is for another account or server")

	// Checked and written under one lock (1.6.0), so the password is judged
	// against the account it is saved beside.
	_, err := s.brain.ChangeConfigChecked(func(cfg *config.Config) error {
		if body.Password == "" && cfg.MailPassword != "" &&
			(user != cfg.MailUser || host != cfg.MailHost || smtp != cfg.SMTPHost) {
			return errOtherAccount
		}

		cfg.MailUser = user
		cfg.MailHost = host
		cfg.SMTPHost = smtp

		// Blank means keep what is saved, not clear it: the form never shows
		// the password, so submitting the form must not wipe it.
		if body.Password != "" {
			cfg.TypeSecret("MAIL_PASSWORD", body.Password)
		}

		return nil
	})

	switch {
	case errors.Is(err, errOtherAccount):
		fail(w, http.StatusBadRequest,
			"Type the password again: the saved one was for another account or server.")

		return

	case err != nil:
		fail(w, http.StatusInternalServerError, err.Error())

		return
	}

	s.handleMailStatus(w, r)
}

// modelRoles is which model does what, for the System tab.
func modelRoles(b *brain.Brain) map[string]any {
	work, talk, reason := b.Roles()

	return map[string]any{
		"work":          work,
		"talk":          talk,
		"reason":        reason,
		"both_resident": b.ModelsBothResident(),
	}
}

// handleConversations lists what was talked about, newest first.
func (s *Server) handleConversations(w http.ResponseWriter, r *http.Request) {
	recent, err := s.brain.DB.RecentConversations(20)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())

		return
	}

	ok(w, map[string]any{"conversations": recent})
}

// handleConversation returns one conversation to be read again.
func (s *Server) handleConversation(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		fail(w, http.StatusBadRequest, "That is not a conversation id.")

		return
	}

	messages, err := s.brain.DB.History(id)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())

		return
	}

	for i := range messages {
		messages[i].Sources = cite.InBulgarian(messages[i].Sources)
	}

	ok(w, map[string]any{"id": id, "messages": messages, "kept_in": s.brain.BrainMark()})
}

// handleGreeting is what the brain says on opening, without being asked.
//
// Composed rather than generated, so it is instant. Asking the model would cost
// most of a minute before it said hello, which defeats the purpose.
/*
 * handleGreeting hands over the opening line, and says it.
 *
 * It was written to the screen and never spoken, which made the assistant's
 * first act a demonstration that it does not talk. Everything after this is
 * answered aloud, so the one message somebody is guaranteed to receive was the
 * only silent one — and on a machine where the voice is genuinely broken that
 * silence is indistinguishable from this.
 *
 * Once per run, not once per request: the page asks again on every reload and
 * a second window asks for itself, neither of which is a new greeting.
 */
// greetingSettle is the pause before the opening line, so the voice and the
// echo canceller are both up before anything is said into the room.
const greetingSettle = 3 * time.Second

// greetingPatience is how long a client waits for the assistant to put its
// greeting into words before being given the plain one.
const greetingPatience = 8 * time.Second

func (s *Server) handleGreeting(w http.ResponseWriter, r *http.Request) {
	// The greeting is phrased by the model when it is not already warm.
	letItThink(w)

	/*
	 * Not a word until somebody has said what to call it.
	 *
	 * On a first run the page asks for a name and an owner before anything
	 * else, and the console behind that card had already asked for the
	 * greeting — so the brain introduced itself, out loud, using the name the
	 * person was at that moment being asked to choose, before they had pressed
	 * anything. Being talked at by a dialog you have not answered yet is not an
	 * introduction; it is the program going ahead without you.
	 *
	 * Refused here rather than in the page, so no window, reload or stale tab
	 * can produce it. And before the Once, not inside it: the greeting is not
	 * being skipped, it is being waited for. Pressing Begin reloads onto a
	 * brain that is no longer new, and it says hello then — by its own name.
	 */
	/*
	 * A first meeting is greeted too, now that there is no card to answer
	 * first: in the model's own words or not at all (see firstmeeting.go).
	 */

	/*
	 * A few seconds for the assistant's own words, and then what it knows
	 * plainly. The phrasing is started when the program does — see
	 * WarmGreeting — so by the time a window opens it is usually already
	 * said; this is only how long the first one waits.
	 */
	said, stop := context.WithTimeout(r.Context(), greetingPatience)
	defer stop()

	// In the language the window is drawn in, which it says.
	greeting := s.brain.GreetInWordsIn(said, r.URL.Query().Get("lang"))

	s.greeted.Do(func() {
		go func() {
			/*
			 * A moment first, for the audio to exist.
			 *
			 * This fires about a second after the window appears, which is
			 * before the echo canceller has been wired up — speaking into that
			 * gap is how the brain ends up hearing itself say hello and
			 * answering it.
			 */
			time.Sleep(greetingSettle)

			/*
			 * Waiting only on its own voice, not on the microphone.
			 *
			 * The first version of this also gave up when speech.Recording()
			 * was true, which is always: the microphone is open from the moment
			 * the program starts and stays open, because that is what a thing
			 * you can talk to does. So the greeting was skipped every single
			 * time, silently, by a guard meant to be polite. Speaking over the
			 * open microphone is the normal case and the echo canceller is
			 * there precisely so it costs nothing — every other answer is
			 * delivered exactly that way.
			 */
			for i := 0; i < 20 && speech.Speaking(); i++ {
				time.Sleep(time.Second)
			}

			if err := speech.SpeakAndWait(context.Background(), greeting.Text); err != nil {
				s.log.Warn("could not speak the greeting", "error", err)
			}
		}()
	})

	/*
	 * And the introduction counts as given once it is on its way.
	 *
	 * Recorded here rather than where it is composed, because those are not
	 * the same event. Marking it while building cost the introduction
	 * entirely: every tool was written down as mentioned, the greeting was
	 * then consumed by something that never showed it, and the one moment the
	 * program had to say what it could do went by with nobody told.
	 */
	s.brain.Delivered(greeting)

	ok(w, greeting)
}

/*
 * handleVoiceSex picks a voice by the only question people actually ask.
 *
 * "Would you like a woman's voice or a man's" is answerable; "alba, amy,
 * lessac, northern_english_male" is a list of names that has to be researched
 * first. The full list stays for anybody who wants a particular one.
 */
func (s *Server) handleVoiceSex(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Sex string `json:"sex"`
	}

	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "Ask for a woman's voice or a man's.")

		return
	}

	sex := strings.ToLower(strings.TrimSpace(body.Sex))

	if sex != "woman" && sex != "man" && sex != "robot" {
		fail(w, http.StatusBadRequest, "Ask for a robot voice, a woman's or a man's.")

		return
	}

	id := speech.PickVoice(sex, s.brain.Cfg.Language)
	if id == "" {
		fail(w, http.StatusNotFound, fmt.Sprintf(
			"There is no %s's voice installed. The others are listed under Engine.", sex))

		return
	}

	speech.SetVoice(id)

	if _, err := s.brain.ChangeConfig(func(cfg *config.Config) { cfg.Voice = id }); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())

		return
	}

	// Spoken back, because a voice chosen from a list of names without hearing
	// one is chosen blind.
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()

		_ = speech.SpeakAndWait(ctx, "This is how I sound.")
	}()

	ok(w, map[string]any{"voice": id, "sex": sex})
}

// handleVoices lists what can read answers aloud.
func (s *Server) handleVoices(w http.ResponseWriter, r *http.Request) {
	ok(w, map[string]any{
		"voices":   speech.Voices(),
		"current":  speech.CurrentVoice().ID,
		"language": speech.Language(),
	})
}

// handleSetVoice chooses a voice and remembers it.
//
// Written to the settings file as well as applied, because a voice somebody
// picked should still be theirs after a restart — and settings live with the
// data, so it travels with the brain to another machine.
func (s *Server) handleSetVoice(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID string `json:"id"`
	}

	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "That is not a voice.")

		return
	}

	speech.SetVoice(body.ID)

	if _, err := s.brain.ChangeConfig(func(cfg *config.Config) { cfg.Voice = body.ID }); err != nil {
		// The voice is in use either way; only remembering it failed.
		ok(w, map[string]any{
			"current": speech.CurrentVoice().ID,
			"warning": "Using it now, but it could not be saved: " + err.Error(),
		})

		return
	}

	ok(w, map[string]any{"current": speech.CurrentVoice().ID})
}

func (s *Server) handleMicrophones(w http.ResponseWriter, r *http.Request) {
	mics, err := speech.Microphones(r.Context())
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())

		return
	}

	/*
	 * Which input the brain will actually record from, alongside the list.
	 *
	 * The "default" flag on each entry is the desktop's opinion, and it is
	 * frequently not the microphone anyone is speaking into — on this machine
	 * it is an analog jack with nothing plugged into it. Showing only that
	 * leaves the person reading a list where the wrong device wears the star
	 * and nothing at all says where the sound is being taken from. That gap is
	 * what let the echo canceller sit on an empty jack for a morning while
	 * every symptom pointed at the recogniser.
	 */
	cancelling, cancellingOn := speech.EchoCancellationOn()

	ok(w, map[string]any{
		"microphones":  mics,
		"inUse":        speech.PreferredMicrophone(r.Context()),
		"cancelling":   cancelling,
		"cancellingOn": cancellingOn,
	})
}

// handleProgress says what the brain is doing at this moment.
//
// Polled while a reply is in flight. A turn here can take minutes — the model
// runs on this machine's processor, and a turn that uses a tool is several
// model calls — so the difference between "working" and "stuck" is a question
// the interface has to be able to answer.
func (s *Server) handleProgress(w http.ResponseWriter, r *http.Request) {
	/*
	 * The step itself, rather than a map rebuilt field by field.
	 *
	 * Copying the fields by hand meant two lists that had to agree and no way
	 * to notice when they stopped. A field added to the step for the interface
	 * to read was simply not copied here, so it existed everywhere except at
	 * the one boundary that mattered — and the feature that depended on it
	 * failed silently, which is how it went unnoticed for as long as it did.
	 *
	 * Every field carries its own json tag, so the shape on the wire is
	 * unchanged and adding one to the step is now enough.
	 */
	ok(w, progress.Now())
}

// handleModelTests reports what each model was measured doing here.
func (s *Server) handleModelTests(w http.ResponseWriter, r *http.Request) {
	tests, err := s.brain.DB.ModelTests()
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())

		return
	}

	ok(w, map[string]any{"tests": tests})
}

// handleModels reports what is installed and what is in use.
func (s *Server) handleModels(w http.ResponseWriter, r *http.Request) {
	client := models.New(s.brain.Cfg.OllamaURL)

	installed, err := client.List(r.Context())
	if err != nil {
		fail(w, http.StatusServiceUnavailable, "Ollama is not answering: "+err.Error())

		return
	}

	chat := workModel(s.brain)

	ok(w, map[string]any{
		"installed": installed,
		"chat":      chat,
		"embedding": s.brain.Cfg.EmbedModel,
		"required":  []string{chat, s.brain.Cfg.EmbedModel},
	})
}

// handleModelMeasure times one model and sees how it asks for a tool.
//
// Run here rather than described, because which model to use is a real decision
// and the numbers that decide it depend entirely on this machine. A model that
// is quick on a graphics card and unusable on four processor cores is not
// something a recommendation can tell you.
func (s *Server) handleModelMeasure(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}

	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body); err != nil || body.Name == "" {
		fail(w, http.StatusBadRequest, "Which model?")

		return
	}

	progress.Set("model", "Testing "+body.Name)
	defer progress.Done()

	result, err := models.New(s.brain.Cfg.OllamaURL).Measure(r.Context(), body.Name)
	if err != nil {
		fail(w, http.StatusBadGateway, err.Error())

		return
	}

	/*
	 * Kept, because it took minutes to find out.
	 *
	 * These were held in the page's memory, so every reload threw them away and
	 * the list went back to saying "not tested here yet" about models that had
	 * been tested at length. They are measurements of this processor and are
	 * the only honest basis for choosing between models.
	 */
	if err := s.brain.DB.RecordModelTest(store.ModelTest{
		Name:     result.Model,
		Seconds:  result.Seconds,
		ToolCall: result.ToolCall,
		Note:     result.Note,
	}); err != nil {
		s.log.Warn("measured a model but could not keep the result", "error", err)
	}

	ok(w, result)
}

// handleModelUse switches the model replies are generated with.
func (s *Server) handleModelUse(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}

	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body); err != nil || body.Name == "" {
		fail(w, http.StatusBadRequest, "Which model?")

		return
	}

	/*
	 * "auto" is a choice, not a model.
	 *
	 * It is the one most turns should be on: the brain picks per turn, so a
	 * greeting is answered by something small and quick and a hard question
	 * reaches the model that can do it. Pinning one by hand makes every turn
	 * pay for the hardest.
	 */
	if strings.EqualFold(body.Name, "auto") {
		if err := s.brain.ChooseAutomatically(); err != nil {
			fail(w, http.StatusInternalServerError, err.Error())

			return
		}

		ok(w, map[string]any{"model": "auto", "auto": true})

		return
	}

	client := models.New(s.brain.Cfg.OllamaURL)

	if !client.Has(r.Context(), body.Name) {
		fail(w, http.StatusBadRequest, body.Name+" is not installed.")

		return
	}

	if err := s.brain.UseModel(body.Name); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())

		return
	}

	ok(w, map[string]any{"chat": body.Name})
}

// handleEmbeddingUse changes the model memories are indexed with.
//
// Rebuilds every vector as part of the change, because the two cannot be
// separated: a table holding vectors from two models ranks by which model made
// each row rather than by meaning. Runs detached — a few hundred facts is a few
// hundred model calls — and reports itself on the progress line.
func (s *Server) handleEmbeddingUse(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}

	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body); err != nil || body.Name == "" {
		fail(w, http.StatusBadRequest, "Which model?")

		return
	}

	if !models.New(s.brain.Cfg.OllamaURL).Has(r.Context(), body.Name) {
		fail(w, http.StatusBadRequest, body.Name+" is not installed.")

		return
	}

	go func() {
		defer progress.Done()

		count, err := s.brain.ReEmbed(context.Background(), body.Name, func(done, total int) {
			progress.Set("embedding", fmt.Sprintf("Re-indexing memories with %s: %d of %d",
				body.Name, done, total))
		})
		if err != nil {
			s.log.Warn("re-indexing failed; the previous model is still in use",
				"model", body.Name, "error", err)

			return
		}

		s.log.Info("re-indexed", "model", body.Name, "facts", count)
	}()

	ok(w, map[string]any{"started": body.Name})
}

// handleAppearance reports what the core is coloured with.
//
// Polled by the page so a change asked for out loud shows up while the sentence
// confirming it is still being spoken.
func (s *Server) handleAppearance(w http.ResponseWriter, r *http.Request) {
	if s.brain.Look == nil {
		ok(w, appearance.Default())

		return
	}

	ok(w, s.brain.Look.Current())
}

// handleSetAppearance changes a colour without going through the model.
//
// The same operation the tool performs, reachable directly. Asking out loud is
// the point of the tool, but a minute of a local model thinking is a long way
// to go to change a colour, and anything the brain can do to this program its
// owner should be able to do without asking permission from it.
func (s *Server) handleSetAppearance(w http.ResponseWriter, r *http.Request) {
	if s.brain.Look == nil {
		fail(w, http.StatusNotFound, "There is no interface to change.")

		return
	}

	var body struct {
		Part   string `json:"part"`
		Colour string `json:"colour"`
	}

	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "Which part, and which colour?")

		return
	}

	if _, err := s.brain.Look.Set(body.Part, body.Colour); err != nil {
		fail(w, http.StatusBadRequest, err.Error())

		return
	}

	ok(w, s.brain.Look.Current())
}

// handleSettings changes what the brain is called and how it behaves.
//
// The same things the brain can change when asked, reachable directly — because
// a minute of a local model thinking is a long way to go to rename something,
// and anything the brain can do to this program its owner should be able to do
// without asking it.
//
// Only the fields present in the request are touched, so a form that knows
// about three settings cannot blank a fourth it has never heard of.
// settingsBody is a post to /api/settings: a field left out is left as it is.
type settingsBody struct {
	Name     *string `json:"name"`
	Owner    *string `json:"owner"`
	WakeWord *string `json:"wake_word"`
	Privacy  *string `json:"privacy"`

	// AlwaysName is whether the name is needed on every sentence.
	AlwaysName *bool `json:"always_name"`

	// AutoModel is whether small talk may go to a quicker model.
	AutoModel *bool `json:"auto_model"`
	// GoalMode is the one consent to work on goals alone.
	GoalMode     *bool `json:"goal_mode"`
	AlwaysSpeak  *bool `json:"always_speak"`
	AlwaysListen *bool `json:"always_listen"`

	// Whether to answer one voice and ignore the rest of the room, and
	// how alike a voice has to be to count as that one.
	OnlyMe     *bool    `json:"only_me"`
	VoiceMatch *float64 `json:"voice_match"`

	// Whether the machine's own sound goes through the canceller.
	CancelRoom *bool `json:"cancel_room"`
	KeepQuiet  *bool `json:"keep_quiet"`

	// QuietHours is the window for heavy work, "22:00-07:00"; empty
	// clears it.
	QuietHours *string `json:"quiet_hours"`

	// VoicePace is how fast its own voice speaks, 1 being the voice's own
	// pace (the Settings screen). It lets nobody do more, so it is open
	// like the other voice fields.
	VoicePace *float64 `json:"voice_pace"`
}

// apply writes the fields of a post onto cfg, quiet being its quiet hours
// already read.
func (body settingsBody) apply(cfg *config.Config, quiet quiethours.Window) {
	if body.Name != nil {
		if name := strings.TrimSpace(*body.Name); name != "" {
			/*
			 * Naming it also gives it something to answer to.
			 *
			 * Only when nothing has been set, so this can never overwrite
			 * a list somebody has tuned. The alternative is a brain that
			 * has a name and does not respond to it, which on first run
			 * reads as broken rather than as a setting left at its
			 * default.
			 */
			untouched := strings.TrimSpace(cfg.WakeWord) == "" ||
				strings.EqualFold(cfg.WakeWord, cfg.Name) ||
				strings.EqualFold(cfg.WakeWord, config.DefaultWakeWord)

			if untouched {
				cfg.WakeWord = name
			}

			cfg.Name = name
		}
	}

	if body.Owner != nil {
		if owner := strings.TrimSpace(*body.Owner); owner != "" {
			cfg.Owner = owner
		}
	}

	if body.WakeWord != nil {
		cfg.WakeWord = strings.TrimSpace(*body.WakeWord)
	}

	if body.AlwaysName != nil {
		cfg.AlwaysName = *body.AlwaysName
	}

	if body.AutoModel != nil {
		cfg.AutoModel = *body.AutoModel
	}

	if body.GoalMode != nil {
		cfg.GoalMode = *body.GoalMode
	}

	if body.AlwaysSpeak != nil {
		cfg.AlwaysSpeak = *body.AlwaysSpeak
	}

	if body.AlwaysListen != nil {
		cfg.AlwaysListen = *body.AlwaysListen
	}

	if body.VoicePace != nil {
		cfg.VoicePace = *body.VoicePace
	}

	if body.OnlyMe != nil {
		cfg.OnlyMe = *body.OnlyMe
	}

	if body.VoiceMatch != nil && *body.VoiceMatch > -1 && *body.VoiceMatch < 1 {
		cfg.VoiceMatch = *body.VoiceMatch
	}

	if body.QuietHours != nil {
		cfg.QuietHours = quiet.String()
	}

	if body.KeepQuiet != nil {
		cfg.KeepQuiet = *body.KeepQuiet
	}

	if body.CancelRoom != nil {
		cfg.CancelRoom = *body.CancelRoom
	}

	// Saved as soon as it is set, and the file existing is what stops the
	// interface asking to be introduced a second time.
	cfg.New = false
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	var body settingsBody

	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<13)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "Those are not settings.")

		return
	}

	// Read before anything is changed: a window that cannot be meant is
	// refused with why, and the rest of the form is not half saved.
	var quiet quiethours.Window

	if body.QuietHours != nil {
		w2, err := quiethours.Parse(*body.QuietHours)
		if err != nil {
			fail(w, http.StatusBadRequest, err.Error())

			return
		}

		quiet = w2
	}

	// A pace nobody would understand is refused, not quietly bent.
	if body.VoicePace != nil && (*body.VoicePace < speech.SlowestPace || *body.VoicePace > speech.FastestPace) {
		fail(w, http.StatusBadRequest, "That is not a pace it can speak at.")

		return
	}

	/*
	 * What would let the assistant do more without asking is the window's
	 * own (ADR 0009 decision 7): goal mode on, privacy opened, the quiet
	 * hours moved, the morning mail on (brain.Widens). Looked at before
	 * anything is changed, so a post refused for one field changes none:
	 * the sound below is rerouted at once, not at the save. Every other
	 * field, and the same fields sent back as they are, stay open to
	 * programs on this computer as before. Only when the settings change
	 * underneath it between this look and the save does the locked check
	 * below refuse after privacy (kept or closed only) and the sound were
	 * already applied: never anything that widens.
	 */
	window := s.mayWiden(r)

	if !window {
		current := s.brain.Settings()
		proposed := current

		body.apply(&proposed, quiet)

		if body.Privacy != nil {
			if mode := strings.TrimSpace(*body.Privacy); mode != "" {
				proposed.Privacy = string(llm.ParseMode(mode))
			}
		}

		if len(brain.Widens(current, proposed)) > 0 {
			s.windowWidens(w, r)

			return
		}
	}

	/*
	 * Answering one voice needs a voice to have been taught.
	 *
	 * Switched on without one, this would either ignore everybody or ignore
	 * nobody, and which of the two it did would depend on a detail nobody can
	 * see. Refused with a reason instead, before anything is changed.
	 */
	if body.OnlyMe != nil && *body.OnlyMe {
		if !voiceprint.Offered() {
			fail(w, http.StatusBadRequest, withdrawnSentence)

			return
		}

		if !voiceprint.Enrolled(s.brain.Root) {
			fail(w, http.StatusBadRequest,
				"Teach it your voice first: there is nothing to compare against yet.")

			return
		}
	}

	if body.Privacy != nil {
		/*
		 * Applied, not merely recorded.
		 *
		 * Setting the field was all this did, and the mode is read once when
		 * the brain is built — so the panel wrote the file, said "Saved", and
		 * the brain went on behaving and reporting as it had before. Somebody
		 * changing their privacy and seeing nothing change concludes the
		 * program is lying to them about it, and they are half right.
		 */
		if mode := strings.TrimSpace(*body.Privacy); mode != "" {
			use := s.brain.UsePrivacy
			if !window {
				use = s.brain.UsePrivacyNoWider
			}

			if _, err := use(mode); err != nil {
				if errors.Is(err, brain.ErrWidensFreedom) {
					s.windowWidens(w, r)

					return
				}

				// Kept private by the office (2.0.0): said with its
				// fixed reason, for the page to say in its language.
				if errors.Is(err, brain.ErrOfficePrivate) {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusConflict)
					_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error(), "why": seat.Why(err)})

					return
				}

				fail(w, http.StatusBadRequest, err.Error())

				return
			}
		}
	}

	/*
	 * Rerouting the machine's sound takes effect at once, not at the next
	 * start.
	 *
	 * Somebody switches this on because music is confusing the brain now, and
	 * an answer of "restart and it will be better" is not one.
	 */
	if body.KeepQuiet != nil {
		// Immediately, and putting back anything currently turned down: a
		// setting about the sound in the room has to take effect in the room.
		speech.DuckOthersWhileTalking(*body.KeepQuiet)
	}

	if body.CancelRoom != nil {
		if *body.CancelRoom {
			if err := speech.CancelWhatThisMachinePlays(r.Context()); err != nil {
				fail(w, http.StatusBadRequest, err.Error())

				return
			}
		} else {
			speech.PutTheSoundBack(r.Context())
		}
	}

	/*
	 * Every field in one change, read and written under the brain's lock
	 * (1.6.0): copying the settings, changing them and saving the copy put
	 * back a group of tools switched off by hand at the same moment.
	 */
	cfg, err := s.brain.ChangeConfigChecked(func(cfg *config.Config) error {
		before := *cfg

		body.apply(cfg, quiet)

		// Read again under the lock the change is made under: a field
		// that was not widened when it was looked at above may be by now.
		// Privacy is not among them here: it was set above, and only
		// through UsePrivacyNoWider when this is not the window.
		if !window && len(brain.Widens(before, *cfg)) > 0 {
			return brain.ErrWidensFreedom
		}

		return nil
	})
	if errors.Is(err, brain.ErrWidensFreedom) {
		s.windowWidens(w, r)

		return
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())

		return
	}

	// Heard on the next sentence, not at the next start.
	if body.VoicePace != nil {
		speech.SetPace(cfg.VoicePace)
	}

	inForce, byOffice := s.brain.PrivacyInForce()

	ok(w, map[string]any{
		"voice_pace":        speech.Pace(),
		"name":              cfg.Name,
		"owner":             cfg.Owner,
		"wake_word":         cfg.WakeWord,
		"privacy":           cfg.Privacy,
		"privacy_in_force":  inForce,
		"privacy_by_office": byOffice,
		"always_name":       cfg.AlwaysName,
		"auto_model":        cfg.AutoModel,
		"goal_mode":         cfg.GoalMode,
		"quiet_hours":       cfg.QuietHours,
		"always_speak":      cfg.AlwaysSpeak,
		"always_listen":     cfg.AlwaysListen,
	})
}

// handleSearch looks through what the brain knows.
//
// By meaning rather than by letters: the query is embedded and compared against
// the memories the same way a reply recalls them. A box that matched substrings
// would be a different and much less useful thing wearing the same clothes.
func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query().Get("q")

	found := s.brain.Search(r.Context(), query, 12)
	results := make([]map[string]any, 0, len(found))

	for _, f := range found {
		results = append(results, map[string]any{
			"id":         f.ID,
			"category":   f.Category,
			"content":    f.Content,
			"content_bg": learning.InBulgarian(f.Source, f.Content),
			"score":      f.Score,
		})
	}

	ok(w, map[string]any{"results": results})
}

// handleMachine reports what the computer is doing.
//
// Separate from status because it changes on a completely different timescale:
// the load is worth re-reading every couple of seconds, and the rest of the
// status is not.
func (s *Server) handleMachine(w http.ResponseWriter, r *http.Request) {
	load := machine.Current()

	// The drives come with it: an external disk filling up is the same kind of
	// fact as memory filling up, and the brain's own data may well be living on
	// one of them.
	drives, _ := storage.Drives(s.brain.Root)

	ok(w, map[string]any{
		"cpu_percent":        load.CPUPercent,
		"cores":              load.Cores,
		"memory_used_bytes":  load.MemoryUsedBytes,
		"memory_total_bytes": load.MemoryTotalBytes,
		"memory_percent":     load.MemoryPercent(),
		"gpu_percent":        load.GPUPercent,
		"gpu_name":           load.GPUName,
		"gpu_known":          load.GPUKnown,
		"drives":             drives,
		"available":          load.Available,
	})
}

// handleLevel reports the live audio level.
//
// Polled frequently by the interface, so it does no work beyond reading a
// value two audio paths are already computing for their own reasons. It
// deliberately reports silence rather than an error when nothing is running:
// "no sound" is the normal answer most of the time, not a failure.
func (s *Server) handleLevel(w http.ResponseWriter, r *http.Request) {
	reading := speech.LiveLevel()

	ok(w, map[string]any{
		"source": reading.Source,
		"level":  reading.Level,
		"floor":  reading.Floor,
		"speech": reading.Speech,
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	ok(w, map[string]any{"status": "ok"})
}

/* ---------- helpers ---------- */

func ok(w http.ResponseWriter, body any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(body)
}

func fail(w http.ResponseWriter, code int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": message})
}

// workModel is the model that answers, which is not always the one configured.
//
// The setting is a default this program shipped with until somebody chooses
// otherwise, and on a machine that cannot run it well the brain uses something
// else. Reading the setting to fill in the interface is how the Core panel came
// to name qwen2.5-coder while every answer was being written by llama3.2.
func workModel(b *brain.Brain) string {
	work, _, _ := b.Roles()

	return work
}

/*
 * handleSteps is the last few things the brain did, for the live panel.
 *
 * Separate from the current step rather than folded into it, because the two
 * are wanted at different rates: the current step is polled several times a
 * second to keep a clock ticking, and the history changes only when the work
 * does.
 */
func (s *Server) handleSteps(w http.ResponseWriter, r *http.Request) {
	ok(w, map[string]any{"steps": progress.Recent()})
}

/*
 * handleInterrupt stops the voice at once.
 *
 * Cutting in by talking has worked for a while — the level detector watches
 * for it while the brain speaks — but that is the only way there was, and it
 * requires being somewhere you can talk. Somebody at the keyboard, or in a
 * room where they would rather not shout, had no way to stop four paragraphs
 * of an answer they could already tell was wrong.
 *
 * Stopping the sound is only half of it. The rest of the answer is abandoned
 * too, because saying the remaining sentences after being cut off is worse
 * than not stopping at all.
 */
func (s *Server) handleInterrupt(w http.ResponseWriter, r *http.Request) {
	speaking := speech.Speaking()

	speech.Interrupt()

	ok(w, map[string]any{"stopped": speaking})
}

/*
 * handleBackground lists work running beside the conversation.
 *
 * It had no endpoint at all: the only way to find out what the brain was doing
 * on its own was to ask it, which means a model call, which on this machine is
 * a minute — to answer a question the program already knew. So work started in
 * the background was invisible unless somebody thought to ask, and something
 * invisible cannot be judged, stopped, or trusted.
 */
func (s *Server) handleBackground(w http.ResponseWriter, r *http.Request) {
	if s.brain.Jobs == nil {
		ok(w, map[string]any{"jobs": []any{}})

		return
	}

	list := s.brain.Jobs.List()

	out := make([]map[string]any, 0, len(list))

	for _, job := range list {
		out = append(out, map[string]any{
			"id":      job.ID,
			"what":    job.What,
			"state":   job.State,
			"seconds": job.Took().Seconds(),
			"result":  job.Result,
			"error":   job.Err,
		})
	}

	ok(w, map[string]any{"jobs": out})
}
