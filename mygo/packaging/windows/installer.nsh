; OpenTodo's additions to the Windows installer that mygo build makes
; (windows.installerInclude in mygo.json; docs/mygo.md, 打包和发布).
;
; The installer itself is MyGo's: a per-user install in
; %LOCALAPPDATA%\Programs\OpenTodo without administrator rights, a Start menu
; shortcut, the entry in Settings > Apps, and an upgrade in place that closes
; the running app first. The data is not in that folder but in
; %APPDATA%\OpenTodo (the database, opentodo.sqlite) and
; %LOCALAPPDATA%\OpenTodo (caches), so an upgrade or an uninstall keeps it.
;
; This adds one page to the uninstaller: a check box, off by default, that
; also removes the data. A silent uninstall (/S) shows no page and keeps it.
; The sign-in token in Windows' Credential Manager stays either way: 设置 ›
; 账号 › 退出登录 before uninstalling removes it.

!include "nsDialogs.nsh"
!include "LogicLib.nsh"

LangString OT_UN_TITLE ${LANG_SIMPCHINESE} "卸载 OpenTodo"
LangString OT_UN_TITLE ${LANG_ENGLISH} "Uninstall OpenTodo"
LangString OT_UN_SUBTITLE ${LANG_SIMPCHINESE} "选择要删除的内容。"
LangString OT_UN_SUBTITLE ${LANG_ENGLISH} "Choose what to remove."
LangString OT_UN_KEEP ${LANG_SIMPCHINESE} "OpenTodo 的任务和设置存在 $APPDATA\OpenTodo，默认留着：重新安装后还在。登录过的账号在服务器上也有一份。"
LangString OT_UN_KEEP ${LANG_ENGLISH} "OpenTodo keeps your tasks and settings in $APPDATA\OpenTodo, which stays by default, there for a reinstall. A signed-in account also has them on the server."
LangString OT_UN_REMOVE ${LANG_SIMPCHINESE} "同时删除这台电脑上的任务和设置"
LangString OT_UN_REMOVE ${LANG_ENGLISH} "Also remove the tasks and settings on this computer"

Var OtRemoveData
Var OtRemoveDataBox

!macro customUnPage
  !insertmacro MUI_HEADER_TEXT "$(OT_UN_TITLE)" "$(OT_UN_SUBTITLE)"
  nsDialogs::Create 1018
  Pop $0
  ${NSD_CreateLabel} 0 0 100% 36u "$(OT_UN_KEEP)"
  Pop $0
  ${NSD_CreateCheckbox} 0 44u 100% 12u "$(OT_UN_REMOVE)"
  Pop $OtRemoveDataBox
  nsDialogs::Show
!macroend

!macro customUnPageLeave
  ${NSD_GetState} $OtRemoveDataBox $OtRemoveData
!macroend

!macro customUnInstall
  ${If} $OtRemoveData == ${BST_CHECKED}
    RMDir /r "$APPDATA\OpenTodo"
    RMDir /r "$LOCALAPPDATA\OpenTodo"
  ${EndIf}
!macroend
