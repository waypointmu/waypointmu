// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

// The same lists as the web client's (waypointmu-web webui/src/platform/diagnostics/sanitize.ts):
// keep them together.

package errreport

const words = `
a abort aborted access active add after again ago all allocate allow allowed already also an and another any api
apply are arg argument arguments arithmetic arity array as assert assertion assign assignment async at attempt
await bad be because been before begin behaviour being below between big bigger bit block blocked body boolean
both bound bounds breach breaches break broken buffer bug bundle busy but by byte bytes cache cairn call callable
callback called caller calls can cancel cancelled cannot cant capability catch cause certificate chain change
changed channel char character chat check checked checksum child chunk circular class clear client clipboard
close closed closure code coerce column command commit compare comparison compile compiled component concat
concatenate concurrent condition config conflict connect connected connection console const constructor contain
content context continue control convert copy core coroutine corrupt could count create created cross current
cycle data database date dead deadline debug declaration declare declared declined decode default define defined
delete denied dependency deprecated depth destructure destructuring detached device did different digest directory
disabled disk dispatch display divide division do document does doesnt dom done download downloaded due duplicate
during each element else empty enable enabled encode encoding end ended engine entry enum env environment eof
equal err error errors escape eval evaluate event events every example exceed exceeded exception execute execution
exist existing exists expect expected expired export exports expression extend extension external extra fail
failed fails failure false fatal fetch field fields file files fill final finally find finished first fit fix flag
float for forbidden format found frame free from front fs full function functions future game garbage gc generator
get getter given global globals gmcp gnext got goto grant greater group gui handle handled handler has have
header heap here hidden hint hook host how http https id identifier if ignored illegal immutable implemented
import in incompatible incomplete incorrect index indexed indexing infinite info inherit init initialize inner
input insert inside install installed installing instance instead int integer interface internal interpreter
interrupted into invalid invoke is isnt item items iterable iterate iterator its javascript job join json just
keep key keys keyword kind known label lambda large last late layout lazy left length less let level library limit
line lines link list listener literal load loaded loading local location lock locked log logic long look loop lost
low lower lua main make malformed manager manifest many map match matching max maximum media member memory menu
message metamethod metatable method methods min minimum mismatch missing mode modify module modules more most
move msdp msg multiple must mutable name named names namespace native near need needed negative nest nested
network never new next nil no node non none nor not nothing notify now null number numeric object objects of off
offer offered offline offset ok old on once one only open opened operand operation operator option optional or
order origin other out outside over overflow override own owned package packages page panel param parameter
parameters parent parse parser parsing part partial path pattern pcall pending per perform permission permissions
pipe place player plugin point pointer policy pop port position possible prefix previous primitive print private
privileged process promise property protected protocol prototype provide provided proxy public publisher push
quota raise raised range rate raw re reach read reading readonly ready realm reason receive received record
recursion recursive redeclaration reduce reference refused regex regexp register registered registry reject
rejected relay release reload remote remove removed rename replace reply report request require required requires
reserved reset resolve resolved resource respond response rest restricted result resume return returned returns
revoked right room root round row rule run running runtime same sandbox save scheduler schema scope screen script
scripts search second section security see seek select self send sent sequence serialize server session set
setter settings setup should shutdown sign signature signed signer size skip slot so socket some sort source
space spread stack stage stale standard start started state statement static status std step still stop stopped
storage store stored strict string strings struct stub style sub subscribe such sum super support supported
suspended switch symbol sync syntax system tab table tables tag take target task tcp temporary term terminate
terminated test text tf than that the their them then there these they thing this those thread three through
throw thrown time timed timeout timer timers title tls to token tokens too top total trace traceback track
transfer tree trigger triggers true trust trusted try tuple two type typed types ui unable unary unauthorized
unavailable uncaught unclosed undeclared undefined under unexpected unhandled unicode unique unit unknown
unmatched unreachable unsafe unset unsigned unsupported unterminated until up update upvalue url usage use used
user using utf valid validate value values var vararg variable variables verify version via view wait warn
warning was wasm way we what when where whether which while whole why widget widgets window windows with within
without worker world worlds wpk wpmu wrap write wrong yet yield you your zero zip
assignment redefine readable writable configurable extensible iterable thenable
append at charat concat entries every filter find findindex flat foreach includes indexof join keys lastindexof
map padstart padend pop push reduce replaceall reverse shift slice some sort splice split startswith endswith
tolowercase touppercase tostring trim unshift values valueof stringify isarray apply bind addeventlistener
queryselector getelementbyid appendchild setattribute textcontent innerhtml classlist style then catch finally
ipairs pairs tonumber unpack select rawget rawset setmetatable getmetatable gsub gmatch sub rep format byte
floor ceil huge random insert remove maxn getn loadstring dofile pcall xpcall
`

const properWords = "Array ArrayBuffer Boolean Date Error Function GMCP HTTP HTTPS JSON JavaScript Lua Map MSDP Number Object Promise Proxy Reflect RegExp Set String Symbol TLS UI URL UTF WeakMap WeakSet WaypointMU Math Uint TF DOM"

var errorTypes = []string{"Error", "TypeError", "RangeError", "ReferenceError", "SyntaxError", "URIError", "EvalError", "AggregateError", "InternalError", "CompileError", "LinkError", "RuntimeError", "DataError", "DataCloneError", "InvalidStateError", "NotAllowedError", "NotFoundError", "NotReadableError", "NotSupportedError", "NoModificationAllowedError", "QuotaExceededError", "SecurityError", "UnknownError", "AbortError", "NetworkError", "TimeoutError"}
