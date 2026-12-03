#ifndef OPENIM_LINUX_WEBVIEW_OVERLAY_H_
#define OPENIM_LINUX_WEBVIEW_OVERLAY_H_

#include <flutter_linux/flutter_linux.h>
#include <gtk/gtk.h>

// Registers the "openim/linux_webview" FlMethodChannel on |engine| and mounts
// native WebKit2GTK WebViews inside a GtkFixed child added to |overlay|.
void openim_linux_webview_register(FlEngine* engine, GtkOverlay* overlay);

#endif  // OPENIM_LINUX_WEBVIEW_OVERLAY_H_
