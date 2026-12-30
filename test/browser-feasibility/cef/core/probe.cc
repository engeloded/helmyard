#include "include/cef_app.h"
#include "include/cef_client.h"
#include "include/cef_devtools_message_observer.h"
#include "include/cef_dialog_handler.h"
#include "include/cef_download_handler.h"
#include "include/cef_request_handler.h"
#include "include/cef_version.h"

#include <fcntl.h>
#include <sys/stat.h>
#include <unistd.h>

#include <charconv>
#include <cstdlib>
#include <iostream>
#include <sstream>
#include <string>
#include <utility>

struct ProxyAuth {
  int port = 0;
  std::string username;
  std::string password;
};

bool ReadProxyAuth(const char* path, ProxyAuth& auth) {
  const int fd = open(path, O_RDONLY | O_CLOEXEC | O_NOFOLLOW | O_NONBLOCK);
  if (fd < 0) {
    return false;
  }
  struct stat info {};
  char buffer[4096];
  const bool private_file = fstat(fd, &info) == 0 && S_ISREG(info.st_mode) &&
                            info.st_uid == getuid() && (info.st_mode & 0077) == 0 &&
                            info.st_size > 0 && info.st_size < static_cast<off_t>(sizeof(buffer));
  const ssize_t length = private_file ? read(fd, buffer, sizeof(buffer)) : -1;
  close(fd);
  if (length <= 0 || length != info.st_size) {
    return false;
  }
  const std::string contents(buffer, length);
  if (contents.find_first_of("\r\0", 0, 2) != std::string::npos) {
    return false;
  }
  std::istringstream lines(contents);
  std::string port, extra;
  if (!std::getline(lines, port) || !std::getline(lines, auth.username) ||
      !std::getline(lines, auth.password) || std::getline(lines, extra)) {
    return false;
  }
  const auto parsed = std::from_chars(port.data(), port.data() + port.size(), auth.port);
  return parsed.ec == std::errc{} && parsed.ptr == port.data() + port.size() &&
         auth.port > 0 && auth.port <= 65535 && !auth.username.empty() && !auth.password.empty();
}

class Probe final : public CefClient,
                    public CefLifeSpanHandler,
                    public CefRenderHandler,
                    public CefDialogHandler,
                    public CefDownloadHandler,
                    public CefRequestHandler,
                    public CefDevToolsMessageObserver {
 public:
  explicit Probe(ProxyAuth auth) : auth_(std::move(auth)) {}

  CefRefPtr<CefLifeSpanHandler> GetLifeSpanHandler() override { return this; }
  CefRefPtr<CefRenderHandler> GetRenderHandler() override { return this; }
  CefRefPtr<CefDialogHandler> GetDialogHandler() override { return this; }
  CefRefPtr<CefDownloadHandler> GetDownloadHandler() override { return this; }
  CefRefPtr<CefRequestHandler> GetRequestHandler() override { return this; }

  bool GetAuthCredentials(CefRefPtr<CefBrowser>, const CefString&, bool is_proxy,
                          const CefString& host, int port, const CefString&,
                          const CefString& scheme, CefRefPtr<CefAuthCallback> callback) override {
    if (!is_proxy || auth_.port == 0 || host != "127.0.0.1" ||
        port != auth_.port || scheme != "basic") {
      return false;
    }
    std::cout << "POLICY AUTH\n";
    callback->Continue(auth_.username, auth_.password);
    return true;
  }

  bool OnFileDialog(CefRefPtr<CefBrowser>, FileDialogMode mode, const CefString&,
                    const CefString&, const std::vector<CefString>&,
                    const std::vector<CefString>&, const std::vector<CefString>&,
                    CefRefPtr<CefFileDialogCallback> callback) override {
    std::cout << "POLICY CHOOSER " << mode << '\n';
    callback->Cancel();
    return true;
  }

  bool CanDownload(CefRefPtr<CefBrowser>, const CefString&, const CefString&) override {
    std::cout << "POLICY DOWNLOAD veto\n";
    return false;
  }

  bool OnBeforeDownload(CefRefPtr<CefBrowser>, CefRefPtr<CefDownloadItem>,
                        const CefString&, CefRefPtr<CefBeforeDownloadCallback>) override {
    std::cout << "POLICY DOWNLOAD before\n";
    // The pinned CEF API cancels by default for the helper's Alloy runtime style.
    return false;
  }

  void OnDownloadUpdated(CefRefPtr<CefBrowser>, CefRefPtr<CefDownloadItem> item,
                         CefRefPtr<CefDownloadItemCallback> callback) override {
    if (item->IsInProgress()) {
      callback->Cancel();
      std::cout << "POLICY DOWNLOAD cancel\n";
    }
  }

  void OnAfterCreated(CefRefPtr<CefBrowser> browser) override {
    ++created_;
    const auto host = browser->GetHost();
    std::cout << "CREATE " << created_ << ' ' << browser->GetIdentifier()
              << ' ' << browser->IsPopup() << ' ' << host->IsWindowRenderingDisabled()
              << ' ' << host->GetRuntimeStyle() << ' ' << host->GetWindowHandle() << '\n';
    if (created_ == 1) {
      page_ = browser;
      observer_ = host->AddDevToolsMessageObserver(this);
    }
  }

  bool OnBeforePopup(CefRefPtr<CefBrowser> browser, CefRefPtr<CefFrame> frame,
                     int popup_id, const CefString& url, const CefString&,
                     CefLifeSpanHandler::WindowOpenDisposition disposition, bool gesture,
                     const CefPopupFeatures&, CefWindowInfo&, CefRefPtr<CefClient>&,
                     CefBrowserSettings&, CefRefPtr<CefDictionaryValue>&, bool*) override {
    std::cout << "CANCEL " << browser->GetIdentifier() << ' ' << popup_id << ' '
              << gesture << ' ' << disposition << ' ' << frame->IsMain() << ' '
              << url.ToString() << '\n';
    return true;
  }

  void OnBeforeClose(CefRefPtr<CefBrowser> browser) override {
    std::cout << "CLOSE " << browser->GetIdentifier() << '\n';
    if (page_ && browser->IsSame(page_)) {
      observer_ = nullptr;
      page_ = nullptr;
      done_ = true;
    }
  }

  void GetViewRect(CefRefPtr<CefBrowser>, CefRect& rect) override {
    rect = CefRect(0, 0, width_, height_);
  }

  void OnPaint(CefRefPtr<CefBrowser> browser, PaintElementType type,
               const RectList&, const void*, int width, int height) override {
    if (type == PET_VIEW && page_ && browser->IsSame(page_)) {
      frame_width_ = width;
      frame_height_ = height;
      ++paints_;
    }
  }

  bool OnDevToolsMessage(CefRefPtr<CefBrowser> browser, const void* message,
                         size_t bytes) override {
    if (page_ && page_->IsSame(browser)) {
      std::cout << "CDP ";
      std::cout.write(static_cast<const char*>(message), bytes);
      std::cout << '\n';
    }
    return true;
  }

  bool done() const { return done_; }

  void Command(const std::string& line) {
    if (line == "close" && !page_) {
      done_ = true;
      return;
    }
    if (!page_) {
      std::cout << "ERROR no page\n";
      return;
    }
    const auto host = page_->GetHost();
    std::istringstream input(line);
    std::string command;
    input >> command;
    if (command == "cdp") {
      const auto message = line.substr(4);
      if (!host->SendDevToolsMessage(message.data(), message.size())) {
        std::cout << "ERROR SendDevToolsMessage\n";
      }
    } else if (command == "load") {
      page_->GetMainFrame()->LoadURL(line.substr(5));
    } else if (command == "back") {
      page_->GoBack();
    } else if (command == "move" || command == "click") {
      CefMouseEvent ev;
      if (input >> ev.x >> ev.y) {
        host->SetFocus(true);
        host->SendMouseMoveEvent(ev, false);
        if (command == "click") {
          ev.modifiers = EVENTFLAG_LEFT_MOUSE_BUTTON;
          host->SendMouseClickEvent(ev, MBT_LEFT, false, 1);
          ev.modifiers = 0;
          host->SendMouseClickEvent(ev, MBT_LEFT, true, 1);
        }
      }
    } else if (command == "text") {
      for (const char key : line.substr(5)) {
        CefKeyEvent ev;
        ev.type = KEYEVENT_CHAR;
        ev.windows_key_code = key;
        ev.character = key;
        ev.unmodified_character = key;
        host->SendKeyEvent(ev);
      }
    } else if (command == "resize") {
      int w, h;
      if (input >> w >> h && w > 0 && h > 0 && w <= 1024 && h <= 1024) {
        width_ = w;
        height_ = h;
        host->WasResized();
      }
    } else if (command == "paint") {
      std::cout << "PAINT " << paints_ << ' ' << frame_width_ << ' '
                << frame_height_ << '\n';
    } else if (command == "close") {
      host->CloseBrowser(true);
    }
  }

 private:
  CefRefPtr<CefBrowser> page_;
  CefRefPtr<CefRegistration> observer_;
  const ProxyAuth auth_;
  int width_ = 640;
  int height_ = 360;
  int frame_width_ = 0;
  int frame_height_ = 0;
  int paints_ = 0;
  int created_ = 0;
  bool done_ = false;

  IMPLEMENT_REFCOUNTING(Probe);
};

class App final : public CefApp, public CefBrowserProcessHandler {
 public:
  explicit App(CefRefPtr<Probe> probe) : probe_(probe) {}
  CefRefPtr<CefBrowserProcessHandler> GetBrowserProcessHandler() override { return this; }

  void OnContextInitialized() override {
    CefWindowInfo window;
    window.SetAsWindowless(0);
    window.runtime_style = CEF_RUNTIME_STYLE_ALLOY;
    CefBrowserSettings browser_settings;
    if (!CefBrowserHost::CreateBrowser(window, probe_, "about:blank", browser_settings,
                                       nullptr, nullptr)) {
      std::cout << "ERROR CreateBrowser\n";
      probe_->Command("close");
    }
  }

 private:
  CefRefPtr<Probe> probe_;
  IMPLEMENT_REFCOUNTING(App);
};

int main(int argc, char** argv) {
  umask(0077);
  const CefMainArgs args(argc, argv);
  const int subprocess = CefExecuteProcess(args, nullptr, nullptr);
  if (subprocess >= 0) {
    return subprocess;
  }

  const char* profile = std::getenv("CEF_PROBE_PROFILE");
  if (!profile) {
    return 64;
  }
  ProxyAuth proxy_auth;
  if (const char* path = std::getenv("CEF_POLICY_PROXY_AUTH_FILE");
      path && !ReadProxyAuth(path, proxy_auth)) {
    std::cerr << "Invalid private CEF proxy-auth fixture file\n";
    return 64;
  }
  std::cout << std::unitbuf << "CEF " << CEF_VERSION << " Chromium "
            << CHROME_VERSION_MAJOR << '.' << CHROME_VERSION_MINOR << '.'
            << CHROME_VERSION_BUILD << '.' << CHROME_VERSION_PATCH << '\n';
  CefSettings settings;
  settings.no_sandbox = false;
  settings.windowless_rendering_enabled = true;
  settings.remote_debugging_port = 0;
  CefString(&settings.root_cache_path) = profile;
  CefString(&settings.cache_path) = std::string(profile) + "/Default";
  auto probe = CefRefPtr<Probe>(new Probe(std::move(proxy_auth)));
  auto app = CefRefPtr<App>(new App(probe));
  if (!CefInitialize(args, settings, app, nullptr)) {
    std::cerr << "CefInitialize failed: " << CefGetExitCode() << '\n';
    return 65;
  }
  fcntl(STDIN_FILENO, F_SETFL, O_NONBLOCK);
  std::string pending;
  bool eof = false;
  while (!probe->done()) {
    CefDoMessageLoopWork();
    char read_buf[4096];
    ssize_t bytes = read(STDIN_FILENO, read_buf, sizeof(read_buf));
    if (bytes > 0) {
      pending.append(read_buf, bytes);
      if (pending.size() > 128 * 1024) {
        probe->Command("close");
      }
      for (auto newline = pending.find('\n'); newline != std::string::npos;
           newline = pending.find('\n')) {
        probe->Command(pending.substr(0, newline));
        pending.erase(0, newline + 1);
      }
    } else if (bytes == 0 && !eof) {
      probe->Command("close");
      eof = true;
    }
    usleep(5000);
  }
  CefShutdown();
  return 0;
}
