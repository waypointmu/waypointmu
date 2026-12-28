;;;; cairn-charset.tf: answers a game's character set menu at connect.
;;;;
;;;; Some games (mostly Russian and Chinese) ask which character set to use before their login screen:
;;;; "3. KOI-8R ... Enter Charset:". This answers such a menu and sets the same encoding for the
;;;; connection: the UTF-8 choice when there is one, else KOI8(-R), else GB (GBK). Nothing is read from
;;;; a list of games; the menu itself is read.
;;;;
;;;; It only does so in the first seconds of a connection, once, when the game is waiting at a question
;;;; that is clearly about the character set. A world whose encoding you set is only ever answered with
;;;; that same encoding (or not at all).
;;;;
;;;; Turn it off:  /set wpmu_charset_menu=off      (in your startup file)

/loaded cairn-charset.tf

;;; How long after connecting a menu is still answered, in seconds.
/set wpmu_cs_wait=30

;;; An option of a numbered menu: "3. KOI-8R", "0) Koi-8", "[2] - KOI8", "2 - KOI8R", "0.KOI-8", "2 for UTF8".
/set wpmu_cs_re_utf=(?i)(?:^|[^0-9a-z.])\[?([0-9][0-9]?)\]?(?:\s*[).:=-]+\s*|\s+for\s+)utf-?8(?![0-9a-z])
/set wpmu_cs_re_koi=(?i)(?:^|[^0-9a-z.])\[?([0-9][0-9]?)\]?(?:\s*[).:=-]+\s*|\s+for\s+)koi-?8(?:-?r)?(?![0-9a-z-])
/set wpmu_cs_re_gb=(?i)(?:^|[^0-9a-z.])\[?([0-9][0-9]?)\]?(?:\s*[).:=-]+\s*|\s+for\s+)gbk?(?![0-9a-z])
/set wpmu_cs_re_opt=(?i)(?:^|\s)\[?[0-9][0-9]?\]?(?:\s*[).-]\s*|\s+for\s+)[a-z]
;;; The question the game is waiting at.
/set wpmu_cs_re_ask=(?i)charset|code ?page|encoding|keytable|kodirov|select one|you select
;;; Chinese games that ask without a numbered menu.
/set wpmu_cs_re_big5=(?i)using big5 (?:font|code) *\??\s*\((?:y/n|yes[|/]no)\)
/set wpmu_cs_re_yesno=(?i)yes[|/]no
/set wpmu_cs_re_gbbig5=(?i)(?:select|input|choose)\s+gb\s+or\s+big5[^.]*[:)?] *$

/def -i -F -q -p2147483647 -hCONNECT wpmu_cs_connect = /wpmu_cs_arm %1

;;; Watch this connection's text. wpmu_has_charset_menu is set by a client that has /charset_menu;
;;; an older one is left alone.
/def -i wpmu_cs_arm = \
    /if ( wpmu_has_charset_menu & wpmu_charset_menu !~ "off" ) \
        /set wpmu_cs_seq=$[wpmu_cs_seq + 1]%; \
        /let _n=%{wpmu_cs_seq}%; \
        /eval /set wpmu_cs_utf%{_n}=%; \
        /eval /set wpmu_cs_koi%{_n}=%; \
        /eval /set wpmu_cs_gb%{_n}=%; \
        /eval /set wpmu_cs_prev%{_n}=%; \
        /eval /set wpmu_cs_cnt%{_n}=0%; \
        /def -i -F -q -p2147483647 -w"%{1}" -mglob -t"*" wpmu_cs_line%{_n} = /wpmu_cs_scan %{_n} %%*%; \
        /def -i -F -q -p2147483647 -w"%{1}" -hPROMPT wpmu_cs_prompt%{_n} = /wpmu_cs_ask %{_n} %{1} %%*%; \
        /repeat -%{wpmu_cs_wait} 1 /wpmu_cs_disarm %{_n}%; \
    /endif

/def -i wpmu_cs_disarm = \
    /if ( ismacro(strcat("wpmu_cs_line", {1})) ) \
        /undef wpmu_cs_line%{1} wpmu_cs_prompt%{1}%; \
        /unset wpmu_cs_utf%{1}%; \
        /unset wpmu_cs_koi%{1}%; \
        /unset wpmu_cs_gb%{1}%; \
        /unset wpmu_cs_prev%{1}%; \
        /unset wpmu_cs_cnt%{1}%; \
    /endif

;;; /wpmu_cs_scan <n> <text>: note the options a line offers. The text is the game's: it is only ever
;;; used as a value, never run.
/def -i wpmu_cs_scan = \
    /let _n=%{1}%; \
    /shift%; \
    /let _t=%{*}%; \
    /if ( _t !~ "" ) \
        /eval /test wpmu_cs_prev%{_n} := _t%; \
        /if ( regmatch(wpmu_cs_re_utf, _t) ) \
            /eval /set wpmu_cs_utf%{_n}=%{P1}%; \
        /endif%; \
        /if ( regmatch(wpmu_cs_re_koi, _t) ) \
            /eval /set wpmu_cs_koi%{_n}=%{P1}%; \
        /endif%; \
        /if ( regmatch(wpmu_cs_re_gb, _t) ) \
            /eval /set wpmu_cs_gb%{_n}=%{P1}%; \
        /endif%; \
        /while ( regmatch(wpmu_cs_re_opt, _t) ) \
            /eval /test wpmu_cs_cnt%{_n} := wpmu_cs_cnt%{_n} + 1%; \
            /test _t := {PR}%; \
        /done%; \
    /endif

;;; /wpmu_cs_ask <n> <world> <prompt>: the game is waiting. Answer if it is asking for the character set.
/def -i wpmu_cs_ask = \
    /let _n=%{1}%; \
    /let _w=%{2}%; \
    /shift 2%; \
    /let _p=%{*}%; \
    /let _q=%{_p}%; \
    /if ( !regmatch("[A-Za-z][A-Za-z]", _p) ) \
        /eval /test _q := strcat(wpmu_cs_prev%{_n}, " ", _p)%; \
    /endif%; \
    /wpmu_cs_scan %{_n} %{_p}%; \
    /if ( regmatch(wpmu_cs_re_big5, _q) ) \
        /let _a=n%; \
        /if ( regmatch(wpmu_cs_re_yesno, _q) ) \
            /let _a=no%; \
        /endif%; \
        /wpmu_cs_try %{_n} %{_w} GBK %{_a}%; \
    /elseif ( regmatch(wpmu_cs_re_gbbig5, _q) ) \
        /wpmu_cs_try %{_n} %{_w} GBK gb%; \
    /elseif ( regmatch(wpmu_cs_re_ask, _q) ) \
        /eval /test _c := wpmu_cs_cnt%{_n}%; \
        /if ( _c >= 2 ) \
            /eval /wpmu_cs_try %{_n} %{_w} UTF-8 %%{wpmu_cs_utf%{_n}}%; \
            /eval /wpmu_cs_try %{_n} %{_w} KOI8-R %%{wpmu_cs_koi%{_n}}%; \
            /eval /wpmu_cs_try %{_n} %{_w} GBK %%{wpmu_cs_gb%{_n}}%; \
        /endif%; \
    /endif

;;; /wpmu_cs_try <n> <world> <charset> <answer>: set the encoding, if this world may take it, and answer.
;;; Once: it stops watching.
/def -i wpmu_cs_try = \
    /if ( {4} !~ "" & ismacro(strcat("wpmu_cs_line", {1})) ) \
        /charset_menu %{2} %{3}%; \
        /if ( {?} ) \
            /echo -w%{2} %% Character set menu: answered %{4} and set %{3}. (/set wpmu_charset_menu=off stops this.)%; \
            /send -w%{2} %{4}%; \
            /wpmu_cs_disarm %{1}%; \
        /endif%; \
    /endif
