use std::io::{BufRead, BufReader};
use std::path::PathBuf;
use std::process::{Child, ChildStdin, Command, Stdio};
use std::sync::Mutex;

use rand::Rng;
use serde::{Deserialize, Serialize};
use tauri::{
    menu::{Menu, MenuItem},
    tray::{MouseButton, MouseButtonState, TrayIconBuilder, TrayIconEvent},
    AppHandle, Emitter, Manager, State, WindowEvent,
};
use tauri_plugin_autostart::MacosLauncher;

#[cfg(target_os = "windows")]
use std::os::windows::process::CommandExt;

#[cfg(target_os = "windows")]
const CREATE_NO_WINDOW: u32 = 0x08000000;

#[derive(Clone, Serialize, Deserialize)]
pub struct SidecarInfo {
    pub addr: String,
    pub token: String,
    pub error: Option<String>,
}

struct SidecarHandle {
    child: Option<Child>,
    _stdin: Option<ChildStdin>,
    info: SidecarInfo,
}

impl SidecarHandle {
    fn shutdown(&mut self) {
        self._stdin = None; // Closes stdin -> signals Go sidecar to exit gracefully
        if let Some(mut c) = self.child.take() {
            let _ = c.kill();
            let _ = c.wait();
        }
    }
}

struct AppState(Mutex<SidecarHandle>);

#[tauri::command]
fn get_sidecar_info(state: State<'_, AppState>) -> SidecarInfo {
    state.0.lock().unwrap().info.clone()
}

#[tauri::command]
fn launch_installer_and_quit(
    app: AppHandle,
    state: State<'_, AppState>,
    installer_path: String,
) -> Result<(), String> {
    let allowed_dir = std::env::temp_dir().join("mofrp-update");
    let canon_dir = std::fs::canonicalize(&allowed_dir)
        .map_err(|e| format!("无法定位更新缓存目录: {e}"))?;
    let canon_target = std::fs::canonicalize(&installer_path)
        .map_err(|e| format!("安装包不存在或无法访问: {e}"))?;
    if !canon_target.starts_with(&canon_dir) || !canon_target.is_file() {
        return Err("非法安装包路径".into());
    }
    #[cfg(target_os = "windows")]
    {
        let is_exe = canon_target
            .extension()
            .and_then(|s| s.to_str())
            .map(|s| s.eq_ignore_ascii_case("exe"))
            .unwrap_or(false);
        if !is_exe {
            return Err("仅支持运行 .exe 安装程序".into());
        }
    }

    // Stop sidecar first so mofrp-client.exe is unlocked before NSIS overwrites it.
    if let Ok(mut guard) = state.0.lock() {
        guard.shutdown();
    }

    let mut cmd = Command::new(&canon_target);
    #[cfg(target_os = "windows")]
    {
        // Silent in-place upgrade: skip the interactive uninstall/reinstall wizard and relaunch after update.
        cmd.args(["/S", "/UPDATE", "/R"]);
    }
    cmd.spawn()
        .map_err(|e| format!("启动安装程序失败: {e}"))?;

    let handle = app.clone();
    std::thread::spawn(move || {
        std::thread::sleep(std::time::Duration::from_millis(250));
        handle.exit(0);
    });
    Ok(())
}

fn generate_hex_secret() -> String {
    let mut rng = rand::rng();
    let mut bytes = [0u8; 24];
    rng.fill(&mut bytes);
    bytes.iter().map(|b| format!("{:02x}", b)).collect()
}

fn resolve_sidecar_path() -> Option<PathBuf> {
    let exe_dir = std::env::current_exe().ok()?.parent()?.to_path_buf();
    let candidates = [
        exe_dir.join("mofrp-client.exe"),
        exe_dir.join("mofrp-client-x86_64-pc-windows-msvc.exe"),
        exe_dir.join("mofrp-client"),
        exe_dir.join("binaries").join("mofrp-client-x86_64-pc-windows-msvc.exe"),
        PathBuf::from("binaries/mofrp-client-x86_64-pc-windows-msvc.exe"),
        PathBuf::from("src-tauri/binaries/mofrp-client-x86_64-pc-windows-msvc.exe"),
        PathBuf::from("../../../bin/mofrp-client.exe"),
    ];
    for p in candidates {
        if p.exists() {
            return Some(p);
        }
    }
    None
}

fn spawn_sidecar() -> SidecarHandle {
    let Some(bin_path) = resolve_sidecar_path() else {
        return SidecarHandle {
            child: None,
            _stdin: None,
            info: SidecarInfo {
                addr: String::new(),
                token: String::new(),
                error: Some("mofrp-client sidecar binary not found".into()),
            },
        };
    };

    let secret = generate_hex_secret();
    let mut cmd = Command::new(&bin_path);
    cmd.args(["sidecar", "--ipc-port", "0"])
        .env("MOFRP_IPC_SECRET", &secret)
        .stdin(Stdio::piped())
        .stdout(Stdio::piped())
        .stderr(Stdio::null());

    #[cfg(target_os = "windows")]
    cmd.creation_flags(CREATE_NO_WINDOW);

    let mut child = match cmd.spawn() {
        Ok(c) => c,
        Err(e) => {
            return SidecarHandle {
                child: None,
                _stdin: None,
                info: SidecarInfo {
                    addr: String::new(),
                    token: String::new(),
                    error: Some(format!("failed to spawn sidecar: {e}")),
                },
            };
        }
    };

    let stdin = child.stdin.take();
    let stdout = child.stdout.take();
    let mut addr = String::new();
    let mut err_msg: Option<String> = None;

    if let Some(out) = stdout {
        let mut reader = BufReader::new(out);
        let mut line = String::new();
        match reader.read_line(&mut line) {
            Ok(_) => {
                if let Ok(v) = serde_json::from_str::<serde_json::Value>(&line) {
                    if let Some(a) = v.get("addr").and_then(|x| x.as_str()) {
                        addr = a.to_string();
                    } else {
                        err_msg = Some(format!("unexpected sidecar handshake: {}", line.trim()));
                    }
                } else {
                    err_msg = Some(format!("malformed sidecar output: {}", line.trim()));
                }
            }
            Err(e) => {
                err_msg = Some(format!("read sidecar handshake failed: {e}"));
            }
        }
    }

    SidecarHandle {
        child: Some(child),
        _stdin: stdin,
        info: SidecarInfo {
            addr,
            token: secret,
            error: err_msg,
        },
    }
}

fn show_main_window(app: &AppHandle) {
    if let Some(win) = app.get_webview_window("main") {
        let _ = win.show();
        let _ = win.unminimize();
        let _ = win.set_focus();
    }
}

#[cfg_attr(mobile, tauri::mobile_entry_point)]
pub fn run() {
    tauri::Builder::default()
        // Single-instance plugin MUST be registered first so a duplicate launch
        // focuses the existing window and exits before spawning another sidecar.
        .plugin(tauri_plugin_single_instance::init(|app, args, _cwd| {
            if !args.iter().any(|a| a == "--minimized") {
                show_main_window(app);
            }
        }))
        .plugin(tauri_plugin_autostart::init(
            MacosLauncher::LaunchAgent,
            Some(vec!["--minimized"]),
        ))
        .invoke_handler(tauri::generate_handler![
            get_sidecar_info,
            launch_installer_and_quit
        ])
        .setup(|app| {
            let sidecar = spawn_sidecar();
            app.manage(AppState(Mutex::new(sidecar)));

            let show_item = MenuItem::with_id(app, "show", "打开 MoFRP", true, None::<&str>)?;
            let pause_item = MenuItem::with_id(app, "pause", "暂停全部隧道", true, None::<&str>)?;
            let resume_item = MenuItem::with_id(app, "resume", "恢复全部隧道", true, None::<&str>)?;
            let quit_item = MenuItem::with_id(app, "quit", "退出程序", true, None::<&str>)?;

            let menu = Menu::with_items(app, &[&show_item, &pause_item, &resume_item, &quit_item])?;

            let mut tray_builder = TrayIconBuilder::new()
                .menu(&menu)
                .tooltip("MoFRP 内网穿透客户端")
                .show_menu_on_left_click(false)
                .on_menu_event(|app, event| match event.id.as_ref() {
                    "show" => show_main_window(app),
                    "pause" => {
                        let _ = app.emit("tray-action", "pause");
                    }
                    "resume" => {
                        let _ = app.emit("tray-action", "resume");
                    }
                    "quit" => {
                        if let Some(state) = app.try_state::<AppState>() {
                            if let Ok(mut guard) = state.0.lock() {
                                guard.shutdown();
                            }
                        }
                        app.exit(0);
                    }
                    _ => {}
                })
                .on_tray_icon_event(|tray, event| {
                    if let TrayIconEvent::Click {
                        button: MouseButton::Left,
                        button_state: MouseButtonState::Up,
                        ..
                    } = event
                    {
                        show_main_window(tray.app_handle());
                    }
                });

            if let Some(icon) = app.default_window_icon() {
                tray_builder = tray_builder.icon(icon.clone());
            }
            let _tray = tray_builder.build(app)?;

            // Hide window if started minimized on Windows login autostart
            if std::env::args().any(|a| a == "--minimized") {
                if let Some(win) = app.get_webview_window("main") {
                    let _ = win.hide();
                }
            }
            Ok(())
        })
        .on_window_event(|window, event| {
            if let WindowEvent::CloseRequested { api, .. } = event {
                api.prevent_close();
                let _ = window.hide();
            }
        })
        .build(tauri::generate_context!())
        .expect("error while building tauri application")
        .run(|app_handle, event| {
            if let tauri::RunEvent::Exit = event {
                if let Some(state) = app_handle.try_state::<AppState>() {
                    if let Ok(mut guard) = state.0.lock() {
                        guard.shutdown();
                    }
                }
            }
        });
}
