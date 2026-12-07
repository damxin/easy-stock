@echo off
setlocal EnableExtensions

rem ============================================================================
rem  push.bat — 提交本地改动并推送到远端
rem
rem  默认目标：origin（damxin/easy-stock）的 main 分支。
rem  推的是 HEAD:main，所以本地分支叫什么不重要（本地是 oss-main，远端是 main）。
rem
rem  用法：
rem    push.bat                        询问提交信息，然后提交并推送
rem    push.bat "feat(k): 改了点东西"   用给定信息提交，然后推送
rem    push.bat -m "message"           同上
rem    push.bat -y                     跳过确认
rem    push.bat -n                     空跑：只显示将要做什么，不改动任何东西
rem    push.bat -b 分支名               推到远端的哪个分支，默认 main
rem    push.bat -r 远程名               推到哪个远程，默认 origin
rem    push.bat -h                     显示本帮助
rem
rem  令牌：依次从当前会话、Machine 级、User 级环境变量读取 GH_TOKEN。
rem  一次性设置（对所有用户生效，需要管理员）：
rem    setx /M GH_TOKEN 你的token
rem ============================================================================

set "DRY_RUN="
set "ASSUME_YES="
set "COMMIT_MSG="
set "PUSH_BRANCH=main"
set "PUSH_REMOTE=origin"
set "GIT_TMP=%TEMP%\push-status-%RANDOM%.txt"

:parse_args
if "%~1"=="" goto args_done
if /i "%~1"=="-h" goto usage
if /i "%~1"=="--help" goto usage
if /i "%~1"=="-y" goto arg_yes
if /i "%~1"=="--yes" goto arg_yes
if /i "%~1"=="-n" goto arg_dry
if /i "%~1"=="--dry-run" goto arg_dry
if /i "%~1"=="-m" goto arg_msg
if /i "%~1"=="--message" goto arg_msg
if /i "%~1"=="-b" goto arg_branch
if /i "%~1"=="--branch" goto arg_branch
if /i "%~1"=="-r" goto arg_remote
if /i "%~1"=="--remote" goto arg_remote
if not defined COMMIT_MSG set "COMMIT_MSG=%~1"
shift
goto parse_args

:arg_yes
set "ASSUME_YES=1"
shift
goto parse_args

:arg_dry
set "DRY_RUN=1"
shift
goto parse_args

:arg_msg
if "%~2"=="" goto bad_arg
set "COMMIT_MSG=%~2"
shift
shift
goto parse_args

:arg_branch
if "%~2"=="" goto bad_arg
set "PUSH_BRANCH=%~2"
shift
shift
goto parse_args

:arg_remote
if "%~2"=="" goto bad_arg
set "PUSH_REMOTE=%~2"
shift
shift
goto parse_args

:args_done

rem --- 找到仓库根目录，之后所有 git 命令都在根目录跑，git add -A 才会覆盖整个仓库 ---
set "REPO_ROOT="
for /f "usebackq delims=" %%r in (`git rev-parse --show-toplevel 2^>nul`) do set "REPO_ROOT=%%r"
if not defined REPO_ROOT goto not_a_repo
cd /d "%REPO_ROOT%"

rem --- 读取令牌：当前会话 → Machine 级 → User 级 ---
if not defined GH_TOKEN call :load_token
if not defined GH_TOKEN goto no_token
set "TOKEN=%GH_TOKEN%"

rem --- 代理：没配就补上；本机没在监听就别配，免得 git 直接不通 ---
call :ensure_proxy

set "PUSH_REMOTE_URL="
for /f "usebackq delims=" %%u in (`git remote get-url %PUSH_REMOTE% 2^>nul`) do set "PUSH_REMOTE_URL=%%u"
if not defined PUSH_REMOTE_URL goto no_remote

set "CUR_BRANCH="
for /f "usebackq delims=" %%b in (`git rev-parse --abbrev-ref HEAD 2^>nul`) do set "CUR_BRANCH=%%b"

echo ============================================================
echo  仓库      : "%REPO_ROOT%"
echo  当前分支  : %CUR_BRANCH%
echo  推送目标  : %PUSH_REMOTE%  %PUSH_REMOTE_URL%
echo  目标分支  : %PUSH_BRANCH%
echo  令牌      : 已就绪，长度 %TOKEN%，内容不打印
echo ============================================================
echo.

if /i "%CUR_BRANCH%"=="oss-main" goto branch_ok
if /i "%CUR_BRANCH%"=="main" goto branch_ok
if defined ASSUME_YES goto branch_ok
echo [注意] 当前分支是 %CUR_BRANCH%，不是 oss-main 也不是 main。
echo        继续会把 %CUR_BRANCH% 上的提交推到 %PUSH_REMOTE%/%PUSH_BRANCH%。
set /p "ANSWER=继续吗？输入 y 继续: "
if /i "%ANSWER%"=="y" goto branch_ok
echo [取消] 没有做任何改动。
goto exit_cancel

:branch_ok

git status --porcelain > "%GIT_TMP%"
set "HAS_CHANGES="
for /f "usebackq delims=" %%l in ("%GIT_TMP%") do set "HAS_CHANGES=1"
if not defined HAS_CHANGES goto nothing_to_commit

echo --- 待提交的改动 ---
type "%GIT_TMP%"
echo.

if defined COMMIT_MSG goto have_msg
set /p "COMMIT_MSG=提交信息，直接回车用默认: "
if defined COMMIT_MSG goto have_msg
set "COMMIT_MSG=chore: update"

:have_msg
if defined ASSUME_YES goto do_commit
echo.
set /p "ANSWER=确认提交并推送？输入 y 继续: "
if /i "%ANSWER%"=="y" goto do_commit
echo [取消] 没有做任何改动。
goto exit_cancel

:do_commit
echo.
echo [1/3] 暂存改动 ...
if defined DRY_RUN goto step2
git add -A
if errorlevel 1 goto add_failed

:step2
echo [2/3] 将要提交的内容 ...
if defined DRY_RUN goto step2_dry
git diff --cached --stat
goto step3

:step2_dry
echo      [空跑] git diff --cached --stat
echo.
echo [3/3] [空跑] 本该执行：
echo        git commit -m "%COMMIT_MSG%"
echo        git push %PUSH_REMOTE% HEAD:%PUSH_BRANCH%
del "%GIT_TMP%" >nul 2>&1
goto exit_ok

:step3
git commit -m "%COMMIT_MSG%"
if errorlevel 1 goto commit_failed

:push
echo.
echo [3/3] 推送到 %PUSH_REMOTE% 的 %PUSH_BRANCH% ...
git -c credential.helper= -c "credential.helper=!f() { echo username=x-access-token; echo password=$TOKEN; }; f" push %PUSH_REMOTE% HEAD:%PUSH_BRANCH%
set "PUSH_EXIT=%ERRORLEVEL%"
del "%GIT_TMP%" >nul 2>&1
if not "%PUSH_EXIT%"=="0" goto push_failed

echo.
echo [完成] 已推送。
for /f "usebackq delims=" %%h in (`git rev-parse --short HEAD`) do echo        提交 %%h
goto exit_ok

:nothing_to_commit
echo [i] 工作区没有改动，跳过提交，直接推送。
del "%GIT_TMP%" >nul 2>&1
goto push

:not_a_repo
echo [错误] 这里不是 git 仓库。
goto exit_fail

:no_token
echo [错误] 找不到 GH_TOKEN。
echo        设置一次即可：setx /M GH_TOKEN 你的token
goto exit_fail

:no_remote
echo [错误] 找不到远程 %PUSH_REMOTE%。
goto exit_fail

:bad_arg
echo [错误] 参数后面缺少取值。
goto usage

:add_failed
echo [错误] git add 失败。
del "%GIT_TMP%" >nul 2>&1
goto exit_fail

:commit_failed
echo [错误] git commit 失败。
del "%GIT_TMP%" >nul 2>&1
goto exit_fail

:push_failed
echo.
echo [失败] git push 返回 %PUSH_EXIT%。
echo        常见原因：令牌没有该仓库的写权限，或者代理没连上。
goto exit_fail

:load_token
set "GH_TOKEN="
for /f "usebackq delims=" %%t in (`powershell -NoProfile -Command "[Environment]::GetEnvironmentVariable('GH_TOKEN','Machine')" 2^>nul`) do set "GH_TOKEN=%%t"
if defined GH_TOKEN goto :eof
for /f "usebackq delims=" %%t in (`powershell -NoProfile -Command "[Environment]::GetEnvironmentVariable('GH_TOKEN','User')" 2^>nul`) do set "GH_TOKEN=%%t"
goto :eof

:ensure_proxy
set "CURRENT_PROXY="
for /f "usebackq delims=" %%p in (`git config --get http.proxy`) do set "CURRENT_PROXY=%%p"
if defined CURRENT_PROXY goto :eof
netstat -ano 2>nul | find "127.0.0.1:10808" | find "LISTENING" >nul
if errorlevel 1 goto :eof
git config http.proxy http://127.0.0.1:10808
echo [i] 已补上 http.proxy=http://127.0.0.1:10808
goto :eof

:usage
echo.
echo push.bat — 提交本地改动并推送到远端
echo.
echo   push.bat                      询问提交信息，然后提交并推送
echo   push.bat "feat(k): 改了点东西" 用给定信息提交，然后推送
echo   push.bat -m "message"         同上
echo   push.bat -y                   跳过确认
echo   push.bat -n                   空跑，只显示将要做什么
echo   push.bat -b 分支名            推到远端的哪个分支，默认 main
echo   push.bat -r 远程名            推到哪个远程，默认 origin
echo   push.bat -h                   显示本帮助
echo.
echo 令牌来自 GH_TOKEN 环境变量：依次查当前会话、Machine 级、User 级。
echo 提交信息里请不要用双引号。
echo.
goto exit_ok

:exit_ok
endlocal & exit /b 0

:exit_cancel
endlocal & exit /b 4

:exit_fail
endlocal & exit /b 1
