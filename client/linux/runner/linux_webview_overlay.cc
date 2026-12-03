#include "linux_webview_overlay.h"

#include <cmath>
#include <cstdint>
#include <cstring>
#include <memory>
#include <string>
#include <unordered_map>

#include <jsc/jsc.h>
#include <webkit2/webkit2.h>

namespace {

constexpr const char* kChannelName = "openim/linux_webview";
constexpr const char* kDraftHandlerName = "openimDraft";
constexpr const char* kControllerDataKey = "openim-linux-webview-controller";

// Read-only postMessage shim forwarding {type: 'openim:draft', text: '...'}
// payloads from sandboxed playable_html / playable_url pages to Dart.
constexpr const char* kOpenImDraftShimJs = R"JS(
(function() {
  if (window.__openimDraftShimInstalled) return;
  window.__openimDraftShimInstalled = true;
  function forwardDraft(data) {
    try {
      if (!data || typeof data !== 'object') return;
      if (data.type !== 'openim:draft') return;
      if (typeof data.text !== 'string') return;
      var text = data.text.trim();
      if (!text || text.length > 1000) return;
      if (window.webkit && window.webkit.messageHandlers &&
          window.webkit.messageHandlers.openimDraft) {
        window.webkit.messageHandlers.openimDraft.postMessage(text);
      }
    } catch (_) {}
  }
  window.addEventListener('message', function(ev) {
    forwardDraft(ev && ev.data);
  });
})();
)JS";

struct LinuxWebViewController;

struct ViewId {
  std::string key;
  std::string str_value;
  int64_t int_value = 0;
  bool is_int = false;

  FlValue* to_fl_value() const {
    if (is_int) {
      return fl_value_new_int(int_value);
    }
    return fl_value_new_string(str_value.c_str());
  }
};

struct WebViewCallbackContext {
  LinuxWebViewController* controller;
  ViewId id;
};

struct WebViewEntry {
  GtkWidget* widget = nullptr;
  WebKitUserContentManager* content_manager = nullptr;
  gulong decide_policy_handler_id = 0;
  gulong progress_handler_id = 0;
  gulong script_message_handler_id = 0;
  std::unique_ptr<WebViewCallbackContext> callback_ctx;
  int width = 0;
  int height = 0;
  bool visible = true;
};

struct LinuxWebViewController {
  FlMethodChannel* channel = nullptr;
  GtkWidget* fixed = nullptr;
  std::unordered_map<std::string, WebViewEntry> views;
};

bool has_http_or_https_scheme(const char* uri) {
  if (uri == nullptr) {
    return false;
  }
  const size_t len = std::strlen(uri);
  size_t prefix_len = 0;
  if (len > 7 && g_ascii_strncasecmp(uri, "http://", 7) == 0) {
    prefix_len = 7;
  } else if (len > 8 && g_ascii_strncasecmp(uri, "https://", 8) == 0) {
    prefix_len = 8;
  } else {
    return false;
  }
  // Require a non-empty host character after the scheme prefix and reject
  // control characters or whitespace.
  if (uri[prefix_len] == '\0' || uri[prefix_len] == '/') {
    return false;
  }
  for (size_t i = 0; i < len; ++i) {
    const unsigned char ch = static_cast<unsigned char>(uri[i]);
    if (ch <= 0x20 || ch == 0x7F) {
      return false;
    }
  }
  return true;
}

bool is_allowed_navigation_uri(const char* uri) {
  if (uri == nullptr) {
    return false;
  }
  if (g_ascii_strcasecmp(uri, "about:blank") == 0) {
    return true;
  }
  return has_http_or_https_scheme(uri);
}

bool get_id_arg(FlValue* args, ViewId* out) {
  if (args == nullptr || fl_value_get_type(args) != FL_VALUE_TYPE_MAP) {
    return false;
  }
  FlValue* val = fl_value_lookup_string(args, "id");
  if (val == nullptr) {
    return false;
  }
  const FlValueType type = fl_value_get_type(val);
  if (type == FL_VALUE_TYPE_INT) {
    out->is_int = true;
    out->int_value = fl_value_get_int(val);
    out->str_value.clear();
    out->key = "i:" + std::to_string(out->int_value);
    return true;
  }
  if (type == FL_VALUE_TYPE_STRING) {
    const char* str = fl_value_get_string(val);
    if (str == nullptr || str[0] == '\0') {
      return false;
    }
    out->is_int = false;
    out->int_value = 0;
    out->str_value = str;
    out->key = "s:" + out->str_value;
    return true;
  }
  return false;
}

bool get_string_arg(FlValue* args, const char* key, std::string* out) {
  if (args == nullptr || fl_value_get_type(args) != FL_VALUE_TYPE_MAP) {
    return false;
  }
  FlValue* val = fl_value_lookup_string(args, key);
  if (val == nullptr || fl_value_get_type(val) != FL_VALUE_TYPE_STRING) {
    return false;
  }
  *out = fl_value_get_string(val);
  return true;
}

bool get_double_arg(FlValue* args, const char* key, double* out) {
  if (args == nullptr || fl_value_get_type(args) != FL_VALUE_TYPE_MAP) {
    return false;
  }
  FlValue* val = fl_value_lookup_string(args, key);
  if (val == nullptr) {
    return false;
  }
  const FlValueType type = fl_value_get_type(val);
  if (type == FL_VALUE_TYPE_FLOAT) {
    *out = fl_value_get_float(val);
    return true;
  }
  if (type == FL_VALUE_TYPE_INT) {
    *out = static_cast<double>(fl_value_get_int(val));
    return true;
  }
  return false;
}

bool get_bool_arg(FlValue* args, const char* key, bool* out) {
  if (args == nullptr || fl_value_get_type(args) != FL_VALUE_TYPE_MAP) {
    return false;
  }
  FlValue* val = fl_value_lookup_string(args, key);
  if (val == nullptr || fl_value_get_type(val) != FL_VALUE_TYPE_BOOL) {
    return false;
  }
  *out = fl_value_get_bool(val) != FALSE;
  return true;
}

gboolean on_decide_policy(WebKitWebView* web_view,
                          WebKitPolicyDecision* decision,
                          WebKitPolicyDecisionType decision_type,
                          gpointer user_data) {
  (void)web_view;
  (void)user_data;

  if (decision_type == WEBKIT_POLICY_DECISION_TYPE_NEW_WINDOW_ACTION) {
    webkit_policy_decision_ignore(decision);
    return TRUE;
  }

  if (decision_type == WEBKIT_POLICY_DECISION_TYPE_NAVIGATION_ACTION) {
    WebKitNavigationPolicyDecision* nav_decision =
        WEBKIT_NAVIGATION_POLICY_DECISION(decision);
    WebKitNavigationAction* action =
        webkit_navigation_policy_decision_get_navigation_action(nav_decision);
    WebKitURIRequest* request = webkit_navigation_action_get_request(action);
    const gchar* uri =
        request != nullptr ? webkit_uri_request_get_uri(request) : nullptr;
    if (!is_allowed_navigation_uri(uri)) {
      webkit_policy_decision_ignore(decision);
      return TRUE;
    }
    webkit_policy_decision_use(decision);
    return TRUE;
  }

  return FALSE;
}

void on_load_progress_changed(GObject* object,
                              GParamSpec* pspec,
                              gpointer user_data) {
  (void)pspec;
  auto* cb_ctx = static_cast<WebViewCallbackContext*>(user_data);
  if (cb_ctx == nullptr || cb_ctx->controller == nullptr ||
      cb_ctx->controller->channel == nullptr || object == nullptr) {
    return;
  }

  const gdouble progress =
      webkit_web_view_get_estimated_load_progress(WEBKIT_WEB_VIEW(object));
  g_autoptr(FlValue) payload = fl_value_new_map();
  fl_value_set_string_take(payload, "id", cb_ctx->id.to_fl_value());
  fl_value_set_string_take(payload, "progress", fl_value_new_float(progress));
  fl_method_channel_invoke_method(cb_ctx->controller->channel, "onProgress",
                                  payload, nullptr, nullptr, nullptr);
}

void on_script_message_received(WebKitUserContentManager* manager,
                                WebKitJavascriptResult* js_result,
                                gpointer user_data) {
  (void)manager;
  auto* cb_ctx = static_cast<WebViewCallbackContext*>(user_data);
  if (cb_ctx == nullptr || cb_ctx->controller == nullptr ||
      cb_ctx->controller->channel == nullptr || js_result == nullptr) {
    return;
  }

  JSCValue* value = webkit_javascript_result_get_js_value(js_result);
  if (value == nullptr || !jsc_value_is_string(value)) {
    return;
  }

  gchar* text = jsc_value_to_string(value);
  if (text == nullptr) {
    return;
  }

  g_autoptr(FlValue) payload = fl_value_new_map();
  fl_value_set_string_take(payload, "id", cb_ctx->id.to_fl_value());
  fl_value_set_string_take(payload, "text", fl_value_new_string(text));
  fl_method_channel_invoke_method(cb_ctx->controller->channel, "onDraft",
                                  payload, nullptr, nullptr, nullptr);
  g_free(text);
}

void cleanup_entry_resources(WebViewEntry* entry, bool destroy_widget) {
  if (entry == nullptr) {
    return;
  }
  if (entry->widget != nullptr) {
    if (entry->decide_policy_handler_id != 0 &&
        g_signal_handler_is_connected(entry->widget,
                                      entry->decide_policy_handler_id)) {
      g_signal_handler_disconnect(entry->widget,
                                  entry->decide_policy_handler_id);
    }
    entry->decide_policy_handler_id = 0;

    if (entry->progress_handler_id != 0 &&
        g_signal_handler_is_connected(entry->widget,
                                      entry->progress_handler_id)) {
      g_signal_handler_disconnect(entry->widget, entry->progress_handler_id);
    }
    entry->progress_handler_id = 0;
  }
  if (entry->content_manager != nullptr) {
    if (entry->script_message_handler_id != 0 &&
        g_signal_handler_is_connected(entry->content_manager,
                                      entry->script_message_handler_id)) {
      g_signal_handler_disconnect(entry->content_manager,
                                  entry->script_message_handler_id);
    }
    entry->script_message_handler_id = 0;
    webkit_user_content_manager_unregister_script_message_handler(
        entry->content_manager, kDraftHandlerName);
    g_object_unref(entry->content_manager);
    entry->content_manager = nullptr;
  }
  if (destroy_widget && entry->widget != nullptr) {
    gtk_widget_destroy(entry->widget);
  }
  entry->widget = nullptr;
  entry->callback_ctx.reset();
}

void dispose_webview(LinuxWebViewController* controller,
                     const std::string& key) {
  auto it = controller->views.find(key);
  if (it == controller->views.end()) {
    return;
  }
  cleanup_entry_resources(&it->second, true);
  controller->views.erase(it);
}

void create_webview(LinuxWebViewController* controller, const ViewId& id) {
  dispose_webview(controller, id.key);

  WebKitWebsiteDataManager* data_manager =
      webkit_website_data_manager_new_ephemeral();
  WebKitWebContext* web_context =
      webkit_web_context_new_with_website_data_manager(data_manager);
  WebKitUserContentManager* content_manager =
      webkit_user_content_manager_new();
  WebKitSettings* settings = webkit_settings_new();

  webkit_settings_set_enable_javascript(settings, TRUE);
  webkit_settings_set_allow_file_access_from_file_urls(settings, FALSE);
  webkit_settings_set_allow_universal_access_from_file_urls(settings, FALSE);
  webkit_settings_set_enable_developer_extras(settings, FALSE);

  WebKitUserScript* draft_shim = webkit_user_script_new(
      kOpenImDraftShimJs, WEBKIT_USER_CONTENT_INJECT_TOP_FRAME,
      WEBKIT_USER_SCRIPT_INJECT_AT_DOCUMENT_START, nullptr, nullptr);
  webkit_user_content_manager_add_script(content_manager, draft_shim);
  webkit_user_script_unref(draft_shim);

  webkit_user_content_manager_register_script_message_handler(
      content_manager, kDraftHandlerName);

  WebKitWebView* web_view = WEBKIT_WEB_VIEW(g_object_new(
      WEBKIT_TYPE_WEB_VIEW, "web-context", web_context, "user-content-manager",
      content_manager, "settings", settings, nullptr));

  g_object_unref(data_manager);
  g_object_unref(web_context);
  g_object_unref(settings);
  // Keep one ref on content_manager inside WebViewEntry for clean disconnect.

  WebViewEntry entry;
  entry.widget = GTK_WIDGET(web_view);
  entry.content_manager = content_manager;
  entry.callback_ctx = std::unique_ptr<WebViewCallbackContext>(
      new WebViewCallbackContext{controller, id});

  entry.decide_policy_handler_id = g_signal_connect(
      web_view, "decide-policy", G_CALLBACK(on_decide_policy), nullptr);
  entry.progress_handler_id =
      g_signal_connect(web_view, "notify::estimated-load-progress",
                       G_CALLBACK(on_load_progress_changed),
                       entry.callback_ctx.get());
  entry.script_message_handler_id = g_signal_connect(
      content_manager, "script-message-received::openimDraft",
      G_CALLBACK(on_script_message_received), entry.callback_ctx.get());

  gtk_fixed_put(GTK_FIXED(controller->fixed), entry.widget, 0, 0);
  gtk_widget_set_size_request(entry.widget, 0, 0);
  gtk_widget_hide(entry.widget);

  controller->views.emplace(id.key, std::move(entry));
}

void update_visibility(const WebViewEntry& entry) {
  if (entry.widget == nullptr) {
    return;
  }
  if (entry.visible && entry.width > 0 && entry.height > 0) {
    gtk_widget_show(entry.widget);
  } else {
    gtk_widget_hide(entry.widget);
  }
}

void method_call_cb(FlMethodChannel* channel,
                    FlMethodCall* method_call,
                    gpointer user_data) {
  (void)channel;
  auto* controller = static_cast<LinuxWebViewController*>(user_data);
  const gchar* method = fl_method_call_get_name(method_call);
  FlValue* args = fl_method_call_get_args(method_call);

  g_autoptr(FlMethodResponse) response = nullptr;

  if (std::strcmp(method, "create") == 0) {
    ViewId id;
    if (!get_id_arg(args, &id)) {
      response = FL_METHOD_RESPONSE(fl_method_error_response_new(
          "INVALID_ARGS", "create requires 'id' (int or non-empty string)",
          nullptr));
    } else {
      create_webview(controller, id);
      response = FL_METHOD_RESPONSE(fl_method_success_response_new(nullptr));
    }
  } else if (std::strcmp(method, "setRect") == 0) {
    ViewId id;
    double x = 0.0;
    double y = 0.0;
    double width = 0.0;
    double height = 0.0;
    if (!get_id_arg(args, &id) || !get_double_arg(args, "x", &x) ||
        !get_double_arg(args, "y", &y) ||
        !get_double_arg(args, "width", &width) ||
        !get_double_arg(args, "height", &height)) {
      response = FL_METHOD_RESPONSE(fl_method_error_response_new(
          "INVALID_ARGS", "setRect requires id, x, y, width, height", nullptr));
    } else {
      auto it = controller->views.find(id.key);
      if (it == controller->views.end()) {
        response = FL_METHOD_RESPONSE(fl_method_error_response_new(
            "NOT_FOUND", "Unknown webview id", nullptr));
      } else {
        WebViewEntry& entry = it->second;
        const int ix = static_cast<int>(std::lround(x));
        const int iy = static_cast<int>(std::lround(y));
        const int iw = width > 0.0 ? static_cast<int>(std::lround(width)) : 0;
        const int ih = height > 0.0 ? static_cast<int>(std::lround(height)) : 0;
        entry.width = iw;
        entry.height = ih;
        gtk_fixed_move(GTK_FIXED(controller->fixed), entry.widget, ix, iy);
        gtk_widget_set_size_request(entry.widget, iw, ih);
        update_visibility(entry);
        response = FL_METHOD_RESPONSE(fl_method_success_response_new(nullptr));
      }
    }
  } else if (std::strcmp(method, "loadUrl") == 0) {
    ViewId id;
    std::string url;
    if (!get_id_arg(args, &id) || !get_string_arg(args, "url", &url)) {
      response = FL_METHOD_RESPONSE(fl_method_error_response_new(
          "INVALID_ARGS", "loadUrl requires id and url", nullptr));
    } else if (!has_http_or_https_scheme(url.c_str())) {
      response = FL_METHOD_RESPONSE(fl_method_error_response_new(
          "BLOCKED_URL", "Only http:// and https:// URLs are allowed",
          nullptr));
    } else {
      auto it = controller->views.find(id.key);
      if (it == controller->views.end()) {
        response = FL_METHOD_RESPONSE(fl_method_error_response_new(
            "NOT_FOUND", "Unknown webview id", nullptr));
      } else {
        webkit_web_view_load_uri(WEBKIT_WEB_VIEW(it->second.widget),
                                 url.c_str());
        response = FL_METHOD_RESPONSE(fl_method_success_response_new(nullptr));
      }
    }
  } else if (std::strcmp(method, "loadHtml") == 0) {
    ViewId id;
    std::string html;
    if (!get_id_arg(args, &id) || !get_string_arg(args, "html", &html)) {
      response = FL_METHOD_RESPONSE(fl_method_error_response_new(
          "INVALID_ARGS", "loadHtml requires id and html", nullptr));
    } else {
      auto it = controller->views.find(id.key);
      if (it == controller->views.end()) {
        response = FL_METHOD_RESPONSE(fl_method_error_response_new(
            "NOT_FOUND", "Unknown webview id", nullptr));
      } else {
        webkit_web_view_load_html(WEBKIT_WEB_VIEW(it->second.widget),
                                  html.c_str(), "about:blank");
        response = FL_METHOD_RESPONSE(fl_method_success_response_new(nullptr));
      }
    }
  } else if (std::strcmp(method, "setVisible") == 0) {
    ViewId id;
    bool visible = false;
    if (!get_id_arg(args, &id) || !get_bool_arg(args, "visible", &visible)) {
      response = FL_METHOD_RESPONSE(fl_method_error_response_new(
          "INVALID_ARGS", "setVisible requires id and visible", nullptr));
    } else {
      auto it = controller->views.find(id.key);
      if (it == controller->views.end()) {
        response = FL_METHOD_RESPONSE(fl_method_error_response_new(
            "NOT_FOUND", "Unknown webview id", nullptr));
      } else {
        it->second.visible = visible;
        update_visibility(it->second);
        response = FL_METHOD_RESPONSE(fl_method_success_response_new(nullptr));
      }
    }
  } else if (std::strcmp(method, "dispose") == 0) {
    ViewId id;
    if (!get_id_arg(args, &id)) {
      response = FL_METHOD_RESPONSE(fl_method_error_response_new(
          "INVALID_ARGS", "dispose requires id", nullptr));
    } else {
      dispose_webview(controller, id.key);
      response = FL_METHOD_RESPONSE(fl_method_success_response_new(nullptr));
    }
  } else {
    response = FL_METHOD_RESPONSE(fl_method_not_implemented_response_new());
  }

  fl_method_call_respond(method_call, response, nullptr);
}

void destroy_controller(gpointer data) {
  auto* controller = static_cast<LinuxWebViewController*>(data);
  if (controller == nullptr) {
    return;
  }
  if (controller->channel != nullptr) {
    fl_method_channel_set_method_call_handler(controller->channel, nullptr,
                                              nullptr, nullptr);
    g_object_unref(controller->channel);
    controller->channel = nullptr;
  }
  for (auto& kv : controller->views) {
    // Parent GtkOverlay/GtkFixed handles destroying child widgets during
    // teardown; only disconnect signals and release content manager refs.
    cleanup_entry_resources(&kv.second, false);
  }
  controller->views.clear();
  delete controller;
}

}  // namespace

void openim_linux_webview_register(FlEngine* engine, GtkOverlay* overlay) {
  if (engine == nullptr || overlay == nullptr) {
    return;
  }

  auto* controller = new LinuxWebViewController();

  controller->fixed = gtk_fixed_new();
  gtk_widget_show(controller->fixed);
  gtk_overlay_add_overlay(overlay, controller->fixed);

  FlBinaryMessenger* messenger = fl_engine_get_binary_messenger(engine);
  g_autoptr(FlStandardMethodCodec) codec = fl_standard_method_codec_new();
  controller->channel = fl_method_channel_new(messenger, kChannelName,
                                              FL_METHOD_CODEC(codec));
  fl_method_channel_set_method_call_handler(controller->channel, method_call_cb,
                                            controller, nullptr);

  g_object_set_data_full(G_OBJECT(overlay), kControllerDataKey, controller,
                         destroy_controller);
}
