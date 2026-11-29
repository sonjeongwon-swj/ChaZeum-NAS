#define _WIN32_WINNT 0x0A00
#define WIN32_LEAN_AND_MEAN
#include <windows.h>
#include <commctrl.h>
#include <shellapi.h>
#include <shlobj.h>
#include <sddl.h>
#include <bcrypt.h>
#include <strsafe.h>
#include <string.h>
#include <wchar.h>
#include "resources.h"
#include "payload_hashes.h"

#define PATH_CHARS 32768
static const WCHAR title[] = L"차즘 NAS 6.2.0.1 통합 설치";

typedef struct {
    int id;
    const WCHAR *argument;
    const WCHAR *folder;
    const WCHAR *desktop;
    const BYTE *digest;
} Role;

static const Role server = {PAYLOAD_SERVER, L"/install-server", L"Server", L"Chazeum-NAS_SERVER.exe", SERVER_HASH};
static const Role client = {PAYLOAD_USER, L"/install-user", L"Client", L"Chazeum-NAS_USER.exe", USER_HASH};

static DWORD report_error(const WCHAR *step, DWORD code) {
    WCHAR detail[1024] = L"", message[1536];
    if (!code) code = ERROR_GEN_FAILURE;
    FormatMessageW(FORMAT_MESSAGE_FROM_SYSTEM | FORMAT_MESSAGE_IGNORE_INSERTS,
                   NULL, code, 0, detail, ARRAYSIZE(detail), NULL);
    StringCchPrintfW(message, ARRAYSIZE(message), L"%ls\n\n%ls\nWindows 코드 %lu", step, detail, code);
    MessageBoxW(NULL, message, title, MB_OK | MB_ICONERROR);
    return code;
}

static DWORD as_error(HRESULT hr) {
    return HRESULT_FACILITY(hr) == FACILITY_WIN32 ? HRESULT_CODE(hr) : (DWORD)hr;
}

static HRESULT choose_role(HINSTANCE app, const Role **out) {
    const TASKDIALOG_BUTTON buttons[] = {
        {PAYLOAD_SERVER, L"서버용 설치(&S)\n자료를 보관하고 공유, 백업, 검색과 저장장치 알림을 관리합니다."},
        {PAYLOAD_USER,   L"사용자용 설치(&U)\nNAS에 접속해 파일을 열고 문서를 검색하거나 이 PC를 백업합니다."}
    };
    TASKDIALOGCONFIG dialog = {0};
    dialog.cbSize = sizeof(dialog);
    dialog.hInstance = app;
    dialog.dwFlags = TDF_USE_COMMAND_LINKS | TDF_ALLOW_DIALOG_CANCELLATION | TDF_SIZE_TO_CONTENT;
    dialog.dwCommonButtons = TDCBF_CANCEL_BUTTON;
    dialog.pszWindowTitle = title;
    dialog.pszMainIcon = MAKEINTRESOURCEW(SETUP_ICON);
    dialog.pszMainInstruction = L"이 PC에서 사용할 역할을 선택하세요.";
    dialog.pszContent = L"선택한 역할만 설치합니다. 설치 시 Windows 관리자 승인이 필요할 수 있습니다.";
    dialog.pszFooter = L"사용할 드라이브와 폴더는 설치한 뒤 직접 고릅니다.";
    dialog.cButtons = ARRAYSIZE(buttons);
    dialog.pButtons = buttons;
    dialog.nDefaultButton = IDCANCEL;
    int choice = IDCANCEL;
    HRESULT hr = TaskDialogIndirect(&dialog, &choice, NULL, NULL);
    *out = choice == PAYLOAD_SERVER ? &server : choice == PAYLOAD_USER ? &client : NULL;
    return hr;
}

static DWORD self_path(WCHAR path[PATH_CHARS]) {
    DWORD length = GetModuleFileNameW(NULL, path, PATH_CHARS);
    if (!length) return GetLastError();
    return length < PATH_CHARS ? ERROR_SUCCESS : ERROR_FILENAME_EXCED_RANGE;
}

/* Keep the download zone, when present, on the role installer passed to the shell. */
static DWORD copy_download_zone(const WCHAR *exe) {
    WCHAR from[PATH_CHARS], to[PATH_CHARS];
    DWORD error = self_path(from);
    if (error) return error;
    if (FAILED(StringCchCatW(from, ARRAYSIZE(from), L":Zone.Identifier")) ||
        FAILED(StringCchPrintfW(to, ARRAYSIZE(to), L"%ls:Zone.Identifier", exe)))
        return ERROR_FILENAME_EXCED_RANGE;
    HANDLE input = CreateFileW(from, GENERIC_READ, FILE_SHARE_READ, NULL, OPEN_EXISTING, 0, NULL);
    if (input == INVALID_HANDLE_VALUE) {
        error = GetLastError();
        if (error == ERROR_FILE_NOT_FOUND || error == ERROR_PATH_NOT_FOUND ||
            error == ERROR_INVALID_NAME || error == ERROR_INVALID_FUNCTION || error == ERROR_NOT_SUPPORTED)
            return ERROR_SUCCESS;
        return error;
    }
    HANDLE output = CreateFileW(to, GENERIC_WRITE, 0, NULL, CREATE_NEW, FILE_ATTRIBUTE_NORMAL, NULL);
    if (output == INVALID_HANDLE_VALUE) {
        error = GetLastError();
    } else {
        BYTE buffer[4096];
        DWORD got = 0, written = 0;
        for (;;) {
            if (!ReadFile(input, buffer, sizeof(buffer), &got, NULL)) { error = GetLastError(); break; }
            if (!got) break;
            if (!WriteFile(output, buffer, got, &written, NULL)) { error = GetLastError(); break; }
            if (written != got) { error = ERROR_WRITE_FAULT; break; }
        }
        if (!CloseHandle(output) && !error) error = GetLastError();
    }
    CloseHandle(input);
    return error;
}

static DWORD write_installer(const Role *role, const WCHAR *path) {
    HRSRC res = FindResourceW(NULL, MAKEINTRESOURCEW(role->id), RT_RCDATA);
    if (!res) return GetLastError();
    HGLOBAL blob = LoadResource(NULL, res);
    if (!blob) return GetLastError();
    const BYTE *data = LockResource(blob);
    DWORD size = SizeofResource(NULL, res);
    if (!data || !size) return ERROR_RESOURCE_DATA_NOT_FOUND;

    BCRYPT_ALG_HANDLE alg;
    BYTE hash[32];
    if (BCryptOpenAlgorithmProvider(&alg, BCRYPT_SHA256_ALGORITHM, NULL, 0) != 0)
        return ERROR_NOT_SUPPORTED;
    NTSTATUS status = BCryptHash(alg, NULL, 0, (PUCHAR)data, size, hash, sizeof(hash));
    BCryptCloseAlgorithmProvider(alg, 0);
    if (status != 0 || memcmp(hash, role->digest, sizeof(hash))) return ERROR_CRC;

    HANDLE output = CreateFileW(path, GENERIC_WRITE, 0, NULL, CREATE_NEW, FILE_ATTRIBUTE_NORMAL, NULL);
    if (output == INVALID_HANDLE_VALUE) return GetLastError();
    DWORD written = 0, error = ERROR_SUCCESS;
    if (!WriteFile(output, data, size, &written, NULL)) error = GetLastError();
    else if (written != size) error = ERROR_WRITE_FAULT;
    else if (!FlushFileBuffers(output)) error = GetLastError();
    if (!CloseHandle(output) && !error) error = GetLastError();
    return error ? error : copy_download_zone(path);
}

static DWORD wait_for_exit(HANDLE process, DWORD *exit_code) {
    if (WaitForSingleObject(process, INFINITE) != WAIT_OBJECT_0) return GetLastError();
    if (!GetExitCodeProcess(process, exit_code)) return GetLastError();
    return ERROR_SUCCESS;
}

static DWORD shell_wait(const WCHAR *verb, const WCHAR *exe, const WCHAR *parameters,
                       const WCHAR *dir, DWORD *exit_code) {
    SHELLEXECUTEINFOW request = {0};
    request.cbSize = sizeof(request);
    request.fMask = SEE_MASK_NOCLOSEPROCESS | SEE_MASK_NOASYNC;
    request.lpVerb = verb;
    request.lpFile = exe;
    request.lpParameters = parameters;
    request.lpDirectory = dir;
    request.nShow = SW_SHOWNORMAL;
    if (!ShellExecuteExW(&request)) return GetLastError();
    if (!request.hProcess) return ERROR_INVALID_HANDLE;
    DWORD error = wait_for_exit(request.hProcess, exit_code);
    CloseHandle(request.hProcess);
    return error;
}

static DWORD launch_desktop(const WCHAR *program_files, const Role *role) {
    WCHAR dir[PATH_CHARS], path[PATH_CHARS];
    if (FAILED(StringCchPrintfW(dir, ARRAYSIZE(dir), L"%ls\\ChaZeumNAS6-Preview\\%ls", program_files, role->folder)) ||
        FAILED(StringCchPrintfW(path, ARRAYSIZE(path), L"%ls\\ChaZeumVPN.exe", dir)))
        return ERROR_FILENAME_EXCED_RANGE;
    SHELLEXECUTEINFOW action = {0};
    action.cbSize = sizeof(action);
    action.fMask = SEE_MASK_NOASYNC;
    action.lpVerb = L"open";
    action.lpFile = path;
    action.lpParameters = L"dashboard";
    action.lpDirectory = dir;
    action.nShow = SW_SHOWNORMAL;
    return ShellExecuteExW(&action) ? ERROR_SUCCESS : GetLastError();
}

/* The child runs the existing role installer with its documented "install" entry point.
   A fresh admin-only directory keeps elevated executable lookup outside user-writable paths. */
static DWORD install_selected(const WCHAR *program_files, const Role *role) {
    WCHAR stage[PATH_CHARS], exe[PATH_CHARS], guid_text[40];
    GUID id;
    HRESULT hr = CoCreateGuid(&id);
    if (FAILED(hr)) return report_error(L"설치 작업 폴더를 만들지 못했습니다.", as_error(hr));
    if (!StringFromGUID2(&id, guid_text, ARRAYSIZE(guid_text)) ||
        FAILED(StringCchPrintfW(stage, ARRAYSIZE(stage), L"%ls\\ChaZeumSetup-%ls", program_files, guid_text)) ||
        FAILED(StringCchPrintfW(exe, ARRAYSIZE(exe), L"%ls\\%ls", stage, role->desktop)))
        return report_error(L"설치 경로를 확인하세요.", ERROR_FILENAME_EXCED_RANGE);

    PSECURITY_DESCRIPTOR descriptor = NULL;
    if (!ConvertStringSecurityDescriptorToSecurityDescriptorW(
            L"D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)", SDDL_REVISION_1, &descriptor, NULL))
        return report_error(L"설치 폴더 접근 권한을 설정하지 못했습니다.", GetLastError());
    SECURITY_ATTRIBUTES sa = {sizeof(sa), descriptor, FALSE};
    /* Only one writer per role, including across interactive Windows sessions. */
    const WCHAR *lock_name = role == &server ? L"Global\\ChaZeumNAS6-Setup-Server" : L"Global\\ChaZeumNAS6-Setup-Client";
    HANDLE lock = CreateMutexW(&sa, FALSE, lock_name);
    DWORD error = lock ? ERROR_SUCCESS : GetLastError();
    if (lock) {
        DWORD wait = WaitForSingleObject(lock, 0);
        if (wait != WAIT_OBJECT_0 && wait != WAIT_ABANDONED)
            error = wait == WAIT_TIMEOUT ? ERROR_INSTALL_ALREADY_RUNNING : GetLastError();
    }
    if (error) {
        if (lock) CloseHandle(lock);
        LocalFree(descriptor);
        if (error == ERROR_INSTALL_ALREADY_RUNNING)
            return report_error(L"같은 역할의 차즘 NAS 설치 창이 열려 있습니다. 작업 표시줄에서 먼저 연 설치 창의 안내를 확인하세요.", error);
        return report_error(L"이 역할의 설치를 시작하지 못했습니다.", error);
    }
    BOOL created = CreateDirectoryW(stage, &sa);
    error = created ? ERROR_SUCCESS : GetLastError();
    LocalFree(descriptor);

    DWORD child = 0;
    if (created) {
        error = write_installer(role, exe);
        /* Both roles install a service. The client desktop itself still opens
           from the original Explorer session after this worker finishes. */
        if (!error) error = shell_wait(L"runas", exe, L"install", stage, &child);
        if (!DeleteFileW(exe) && GetLastError() != ERROR_FILE_NOT_FOUND)
            MoveFileExW(exe, NULL, MOVEFILE_DELAY_UNTIL_REBOOT);
        if (!RemoveDirectoryW(stage))
            MoveFileExW(stage, NULL, MOVEFILE_DELAY_UNTIL_REBOOT);
    }
    ReleaseMutex(lock);
    CloseHandle(lock);

    if (error) return report_error(L"선택한 역할의 설치 파일을 준비하거나 실행하지 못했습니다.", error);
    /* The original installer shows its detailed error before returning 1. */
    if (child == 1) return child;
    if (child) return report_error(L"선택한 역할의 설치가 완료되지 않았습니다.", child);
    if (role == &server) {
        error = launch_desktop(program_files, role);
        if (error) return report_error(L"서버용은 설치됐지만 창을 열지 못했습니다.", error);
    }
    return ERROR_SUCCESS;
}

static DWORD request_install(const Role *role, DWORD *exit_code) {
    WCHAR self[PATH_CHARS];
    DWORD error = self_path(self);
    return error ? error : shell_wait(L"runas", self, role->argument, NULL, exit_code);
}

static DWORD run_setup(HINSTANCE app, int argc, WCHAR **argv, const WCHAR *program_files) {
    const Role *role = NULL;
    if (argc == 2) {
        if (!wcscmp(argv[1], server.argument)) role = &server;
        else if (!wcscmp(argv[1], client.argument)) role = &client;
        if (role) {
            if (!IsUserAnAdmin()) return report_error(L"설치를 진행하려면 관리자 승인이 필요합니다.", ERROR_ELEVATION_REQUIRED);
            return install_selected(program_files, role);
        }
    }
    if (argc != 1) return report_error(L"설치 파일을 다시 열고 역할을 선택하세요.", ERROR_INVALID_PARAMETER);

    HRESULT hr = choose_role(app, &role);
    if (FAILED(hr)) return report_error(L"역할 선택 창을 열지 못했습니다.", as_error(hr));
    if (!role) return ERROR_CANCELLED;

    DWORD child = 0;
    if (IsUserAnAdmin()) {
        child = install_selected(program_files, role);
        if (!child && role == &client)
            MessageBoxW(NULL, L"사용자용을 설치했습니다. 현재 창은 관리자 권한입니다.\n원래 Windows 계정으로 드라이브를 연결하려면 시작 메뉴에서 ‘차즘 NAS 사용자용’을 여세요.", title, MB_OK | MB_ICONINFORMATION);
        return child;
    }
    DWORD error = request_install(role, &child);
    if (error == ERROR_CANCELLED) return error;
    if (error) return report_error(L"Windows에서 설치를 시작하지 못했습니다.", error);
    if (!child && role == &client) {
        /* Map drives in the original user's Explorer session, outside the elevated worker. */
        error = launch_desktop(program_files, role);
        if (error) return report_error(L"사용자용은 설치됐지만 창을 열지 못했습니다.", error);
    }
    return child;
}

int WINAPI wWinMain(HINSTANCE app, HINSTANCE previous, PWSTR command, int show) {
    (void)previous; (void)command; (void)show;
    HRESULT hr = CoInitializeEx(NULL, COINIT_APARTMENTTHREADED);
    if (FAILED(hr)) return (int)report_error(L"Windows 설치 화면을 준비하지 못했습니다.", as_error(hr));
    int argc = 0;
    WCHAR **argv = CommandLineToArgvW(GetCommandLineW(), &argc);
    PWSTR program_files = NULL;
    DWORD result;
    if (!argv) result = report_error(L"실행 요청을 읽지 못했습니다.", GetLastError());
    else if (FAILED(hr = SHGetKnownFolderPath(&FOLDERID_ProgramFiles, KF_FLAG_DEFAULT, NULL, &program_files)))
        result = report_error(L"Windows 프로그램 설치 폴더를 찾지 못했습니다.", as_error(hr));
    else result = run_setup(app, argc, argv, program_files);
    CoTaskMemFree(program_files);
    if (argv) LocalFree(argv);
    CoUninitialize();
    return (int)result;
}
