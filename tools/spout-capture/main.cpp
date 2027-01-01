#ifndef NOMINMAX
#define NOMINMAX
#endif

#include <windows.h>
#include <io.h>
#include <fcntl.h>
#include <cstdio>
#include <wincodec.h>

#include <chrono>
#include <algorithm>
#include <cctype>
#include <cstddef>
#include <cstdint>
#include <ctime>
#include <filesystem>
#include <fstream>
#include <iomanip>
#include <iostream>
#include <cmath>
#include <limits>
#include <memory>
#include <sstream>
#include <string>
#include <utility>
#include <thread>
#include <vector>

#include "SpoutLibrary.h"
#include "capture_logic.h"

using spout_capture::CaptureFrameState;
using spout_capture::CaptureObservation;
using spout_capture::FrameStats;
using spout_capture::analyze_rgba_frame;
using spout_capture::capture_frame_state_code;
using spout_capture::capture_frame_state_message;
using spout_capture::classify_capture_frame_state;
using spout_capture::format_frame_stats;
using spout_capture::is_blank_frame;

namespace {

constexpr unsigned int kMaxSpoutSenderDimension = 16384;
constexpr size_t kMaxSpoutSenderPixels = 16u * 1024u * 1024u;
constexpr size_t kMaxSpoutSenderRgbaBytes = 64u * 1024u * 1024u;
constexpr size_t kBytesPerRgbaPixel = 4;
constexpr size_t kMaxCaptureSessionRgbaBytes = 512u * 1024u * 1024u;

struct SenderInfo {
  std::string name;
  unsigned int width = 0;
  unsigned int height = 0;
  std::string host_path;
};

struct Options {
  bool list_senders = false;
  bool capture = false;
  bool capture_session = false;
  bool diagnose = false;
  bool show_version = false;
  std::string sender;
  std::filesystem::path output;
  std::filesystem::path output_dir;
  std::filesystem::path debug_dir;
  int timeout_ms = 10000;
  int duration_ms = 10000;
  int interval_ms = 250;
  int debug_frames = 0;
  bool debug_frames_set = false;
};

std::string json_escape(const std::string &value) {
  std::ostringstream out;
  for (unsigned char c : value) {
    switch (c) {
    case '"':
      out << "\\\"";
      break;
    case '\\':
      out << "\\\\";
      break;
    case '\b':
      out << "\\b";
      break;
    case '\f':
      out << "\\f";
      break;
    case '\n':
      out << "\\n";
      break;
    case '\r':
      out << "\\r";
      break;
    case '\t':
      out << "\\t";
      break;
    default:
      if (c < 0x20) {
        out << "\\u";
        const char *hex = "0123456789abcdef";
        out << "00" << hex[(c >> 4) & 0x0f] << hex[c & 0x0f];
      } else {
        out << c;
      }
    }
  }
  return out.str();
}

std::string helper_version() {
#ifdef SPOUT_CAPTURE_VERSION
  return SPOUT_CAPTURE_VERSION;
#else
  return "unknown";
#endif
}

void print_help() {
  std::cout << "spout-capture --help\n"
            << "spout-capture --version\n"
            << "spout-capture --list-senders [--sender name]\n"
            << "spout-capture --capture [--sender name] --output file.png --timeout-ms 10000\n"
            << "              [--debug-dir directory] [--debug-frames 8]\n"
            << "spout-capture --capture-session [--sender name] --output-dir directory --timeout-ms 10000\n"
            << "              stdin commands: warmup, capture, finish\n"
            << "spout-capture --diagnose --debug-dir directory [--sender name] [--output file.png]\n"
            << "              [--duration-ms 10000] [--interval-ms 250] [--debug-frames 8]\n";
}

void print_version() {
  std::cout << "{\"ok\":true,\"name\":\"spout-capture\",\"version\":\""
            << json_escape(helper_version()) << "\"}\n";
}

void write_senders_json(std::ostream &out, const std::vector<SenderInfo> &senders) {
  out << "[";
  for (size_t i = 0; i < senders.size(); ++i) {
    if (i > 0) {
      out << ",";
    }
    out << "{\"name\":\"" << json_escape(senders[i].name) << "\",\"width\":"
        << senders[i].width << ",\"height\":" << senders[i].height
        << ",\"hostPath\":\"" << json_escape(senders[i].host_path) << "\"}";
  }
  out << "]";
}

void print_error(const std::string &code, const std::string &message, const std::vector<SenderInfo> &senders = {}) {
  std::cout << "{\"ok\":false,\"code\":\"" << json_escape(code)
            << "\",\"message\":\"" << json_escape(message) << "\"";
  if (!senders.empty()) {
    std::cout << ",\"senders\":";
    write_senders_json(std::cout, senders);
  }
  std::cout << "}\n";
}

void print_sender_dimension_error(const std::string &code, const std::string &message,
                                 const std::string &sender_name, unsigned int width,
                                 unsigned int height, const std::vector<SenderInfo> &senders = {}) {
  std::cout << "{\"ok\":false,\"code\":\"" << json_escape(code)
            << "\",\"message\":\"" << json_escape(message) << "\""
            << ",\"senderName\":\"" << json_escape(sender_name) << "\""
            << ",\"width\":" << width << ",\"height\":" << height;
  if (!senders.empty()) {
    std::cout << ",\"senders\":";
    write_senders_json(std::cout, senders);
  }
  std::cout << "}\n";
}

void print_capture_error(const std::string &code, const std::string &message, const std::string &sender_name,
                         unsigned int width, unsigned int height, const CaptureObservation &observation,
                         const FrameStats &stats, const std::vector<SenderInfo> &senders = {},
                         const std::string &debug_dir = {}, int debug_frames = 0) {
  std::cout << "{\"ok\":false,\"code\":\"" << json_escape(code)
            << "\",\"message\":\"" << json_escape(message) << "\""
            << ",\"senderName\":\"" << json_escape(sender_name) << "\""
            << ",\"width\":" << width << ",\"height\":" << height
            << ",\"frame\":" << observation.last_sender_frame
            << ",\"frameState\":\"" << capture_frame_state_code(classify_capture_frame_state(observation)) << "\""
            << ",\"receiveAttempts\":" << observation.receive_attempts
            << ",\"receiveSuccesses\":" << observation.receive_successes
            << ",\"firstFrame\":" << observation.first_sender_frame
            << ",\"lastReceivedFrame\":" << observation.last_received_frame
            << ",\"frameStats\":{\"samples\":" << stats.samples
            << ",\"mean\":" << stats.mean
            << ",\"stddev\":" << stats.stddev
            << ",\"nearWhiteRatio\":" << stats.near_white_ratio
            << ",\"nearBlackRatio\":" << stats.near_black_ratio
            << ",\"transparentRatio\":" << stats.transparent_ratio << "}"
            << ",\"frameStatsText\":\"" << json_escape(format_frame_stats(stats)) << "\"";
  if (!debug_dir.empty()) {
    std::cout << ",\"debugDir\":\"" << json_escape(debug_dir) << "\",\"debugFrames\":" << debug_frames;
  }
  if (!senders.empty()) {
    std::cout << ",\"senders\":";
    write_senders_json(std::cout, senders);
  }
  std::cout << "}\n";
}

bool checked_multiply_size(size_t lhs, size_t rhs, size_t *out) {
  if (lhs != 0 && rhs > std::numeric_limits<size_t>::max() / lhs) {
    return false;
  }
  *out = lhs * rhs;
  return true;
}

std::string sender_dimension_error_message(unsigned int width, unsigned int height,
                                           const std::string &reason) {
  std::ostringstream out;
  out << "Spout sender dimensions " << width << "x" << height << " are invalid: " << reason
      << " (max dimension " << kMaxSpoutSenderDimension
      << ", max pixels " << kMaxSpoutSenderPixels
      << ", max RGBA bytes " << kMaxSpoutSenderRgbaBytes << ")";
  return out.str();
}

bool validate_sender_dimensions(unsigned int width, unsigned int height, size_t *pixel_count,
                                size_t *rgba_bytes, std::string *error) {
  if (width == 0 || height == 0) {
    *error = sender_dimension_error_message(width, height, "sender returned zero-sized dimensions");
    return false;
  }
  if (width > kMaxSpoutSenderDimension || height > kMaxSpoutSenderDimension) {
    *error = sender_dimension_error_message(width, height, "sender dimensions exceed the configured limit");
    return false;
  }
  size_t pixels = 0;
  if (!checked_multiply_size(static_cast<size_t>(width), static_cast<size_t>(height), &pixels)) {
    *error = sender_dimension_error_message(width, height, "pixel count multiplication overflowed");
    return false;
  }
  if (pixels > kMaxSpoutSenderPixels) {
    *error = sender_dimension_error_message(width, height, "pixel count exceeds the configured limit");
    return false;
  }
  size_t bytes = 0;
  if (!checked_multiply_size(pixels, kBytesPerRgbaPixel, &bytes)) {
    *error = sender_dimension_error_message(width, height, "RGBA byte count multiplication overflowed");
    return false;
  }
  if (bytes > kMaxSpoutSenderRgbaBytes) {
    *error = sender_dimension_error_message(width, height, "RGBA byte count exceeds the configured limit");
    return false;
  }
  *pixel_count = pixels;
  *rgba_bytes = bytes;
  return true;
}

bool parse_int(const std::string &value, int *out) {
  try {
    size_t used = 0;
    int parsed = std::stoi(value, &used, 10);
    if (used != value.size()) {
      return false;
    }
    *out = parsed;
    return true;
  } catch (...) {
    return false;
  }
}

bool parse_args(int argc, char **argv, Options *options, std::string *error) {
  for (int i = 1; i < argc; ++i) {
    std::string arg = argv[i];
    if (arg == "--list-senders") {
      options->list_senders = true;
    } else if (arg == "--capture") {
      options->capture = true;
    } else if (arg == "--capture-session") {
      options->capture_session = true;
    } else if (arg == "--diagnose") {
      options->diagnose = true;
    } else if (arg == "--version") {
      options->show_version = true;
    } else if (arg == "--sender") {
      if (++i >= argc) {
        *error = "--sender requires a value";
        return false;
      }
      options->sender = argv[i];
    } else if (arg == "--output") {
      if (++i >= argc) {
        *error = "--output requires a value";
        return false;
      }
      options->output = std::filesystem::path(argv[i]);
    } else if (arg == "--output-dir") {
      if (++i >= argc) {
        *error = "--output-dir requires a value";
        return false;
      }
      options->output_dir = std::filesystem::path(argv[i]);
    } else if (arg == "--debug-dir") {
      if (++i >= argc) {
        *error = "--debug-dir requires a value";
        return false;
      }
      options->debug_dir = std::filesystem::path(argv[i]);
    } else if (arg == "--debug-frames") {
      if (++i >= argc || !parse_int(argv[i], &options->debug_frames)) {
        *error = "--debug-frames requires an integer value";
        return false;
      }
      options->debug_frames_set = true;
    } else if (arg == "--timeout-ms") {
      if (++i >= argc || !parse_int(argv[i], &options->timeout_ms)) {
        *error = "--timeout-ms requires an integer value";
        return false;
      }
    } else if (arg == "--duration-ms") {
      if (++i >= argc || !parse_int(argv[i], &options->duration_ms)) {
        *error = "--duration-ms requires an integer value";
        return false;
      }
    } else if (arg == "--interval-ms") {
      if (++i >= argc || !parse_int(argv[i], &options->interval_ms)) {
        *error = "--interval-ms requires an integer value";
        return false;
      }
    } else if (arg == "--help" || arg == "-h") {
      print_help();
      std::exit(0);
    } else {
      *error = "unknown argument: " + arg;
      return false;
    }
  }
  if (options->show_version) {
    print_version();
    std::exit(0);
  }
  int modes = 0;
  if (options->list_senders) {
    modes++;
  }
  if (options->capture) {
    modes++;
  }
  if (options->capture_session) {
    modes++;
  }
  if (options->diagnose) {
    modes++;
  }
  if (modes != 1) {
    *error = "specify exactly one of --list-senders, --capture, --capture-session, or --diagnose";
    return false;
  }
  if (options->capture && options->output.empty()) {
    *error = "--capture requires --output";
    return false;
  }
  if (options->capture_session && options->output_dir.empty()) {
    *error = "--capture-session requires --output-dir";
    return false;
  }
  if (options->diagnose && options->debug_dir.empty()) {
    *error = "--diagnose requires --debug-dir";
    return false;
  }
  if (options->timeout_ms < 100) {
    options->timeout_ms = 100;
  }
  if (options->duration_ms < 100) {
    options->duration_ms = 100;
  }
  if (options->duration_ms > 120000) {
    options->duration_ms = 120000;
  }
  if (options->interval_ms < 30) {
    options->interval_ms = 30;
  }
  if (options->interval_ms > 5000) {
    options->interval_ms = 5000;
  }
  if (!options->debug_dir.empty()) {
    if (options->debug_frames <= 0) {
      options->debug_frames = 8;
    }
    if (options->debug_frames > 120) {
      options->debug_frames = 120;
    }
  } else if (options->debug_frames_set) {
    *error = "--debug-frames requires --debug-dir";
    return false;
  }
  return true;
}

std::string wide_to_utf8(const std::wstring &value) {
  if (value.empty()) {
    return {};
  }
  int size = WideCharToMultiByte(CP_UTF8, 0, value.c_str(), -1, nullptr, 0, nullptr, nullptr);
  if (size <= 0) {
    return {};
  }
  std::string out(static_cast<size_t>(size - 1), '\0');
  WideCharToMultiByte(CP_UTF8, 0, value.c_str(), -1, out.data(), size, nullptr, nullptr);
  return out;
}

std::string lower_copy(std::string value) {
  std::transform(value.begin(), value.end(), value.begin(), [](unsigned char c) {
    return static_cast<char>(std::tolower(c));
  });
  return value;
}

void force_opaque_alpha(std::vector<unsigned char> &rgba) {
  for (size_t i = 3; i < rgba.size(); i += 4) {
    rgba[i] = 255;
  }
}

std::string timestamp_utc() {
  auto now = std::chrono::system_clock::now();
  auto seconds = std::chrono::time_point_cast<std::chrono::seconds>(now);
  std::time_t t = std::chrono::system_clock::to_time_t(seconds);
  std::tm utc = {};
  gmtime_s(&utc, &t);
  char timestamp[32] = {};
  std::strftime(timestamp, sizeof(timestamp), "%Y-%m-%dT%H:%M:%SZ", &utc);
  return timestamp;
}

std::string timestamp_file_utc() {
  auto now = std::chrono::system_clock::now();
  auto seconds = std::chrono::time_point_cast<std::chrono::seconds>(now);
  std::time_t t = std::chrono::system_clock::to_time_t(seconds);
  std::tm utc = {};
  gmtime_s(&utc, &t);
  char timestamp[32] = {};
  std::strftime(timestamp, sizeof(timestamp), "%Y%m%dT%H%M%SZ", &utc);
  return timestamp;
}

void write_frame_stats_json(std::ostream &out, const FrameStats &stats) {
  out << "{\"samples\":" << stats.samples
      << ",\"mean\":" << stats.mean
      << ",\"stddev\":" << stats.stddev
      << ",\"nearWhiteRatio\":" << stats.near_white_ratio
      << ",\"nearBlackRatio\":" << stats.near_black_ratio
      << ",\"transparentRatio\":" << stats.transparent_ratio << "}";
}

struct DebugRecorder {
  bool enabled = false;
  std::filesystem::path dir;
  std::ofstream log;
  std::ofstream frames_jsonl;
  std::string session_id;
  int max_frames = 0;
  int dumped_frames = 0;

  void start(const Options &options, std::string *error) {
    if (options.debug_dir.empty()) {
      return;
    }
    dir = options.debug_dir;
    session_id = timestamp_file_utc() + "_pid" + std::to_string(GetCurrentProcessId());
    max_frames = options.debug_frames;
    std::error_code ec;
    std::filesystem::create_directories(dir, ec);
    if (ec) {
      *error = "debug directory could not be created: " + ec.message();
      return;
    }
    log.open(dir / "spout-capture-debug.log", std::ios::app);
    frames_jsonl.open(dir / "frames.jsonl", std::ios::app);
    if (!log || !frames_jsonl) {
      *error = "debug log files could not be opened";
      return;
    }
    enabled = true;
    log_event("debug recording started dir=\"" + dir.u8string() + "\" session=\"" + session_id +
              "\" max_frames=" + std::to_string(max_frames));
  }

  void log_event(const std::string &message) {
    if (!enabled || !log) {
      return;
    }
    log << timestamp_utc() << " " << message << "\n";
    log.flush();
  }

  void dump_frame(const std::vector<unsigned char> &rgba, unsigned int width, unsigned int height,
                  int64_t sender_frame, const FrameStats &stats) {
    if (!enabled || dumped_frames >= max_frames || width == 0 || height == 0 || rgba.empty()) {
      return;
    }
    const int next_index = dumped_frames + 1;
    std::ostringstream base;
    base << session_id << "_frame_" << std::setw(6) << std::setfill('0') << next_index;
    const std::filesystem::path raw_path = dir / (base.str() + ".rgba");
    const std::filesystem::path json_path = dir / (base.str() + ".json");
    std::ofstream raw(raw_path, std::ios::binary);
    if (!raw) {
      log_event("debug frame raw file open failed path=\"" + raw_path.u8string() + "\"");
      return;
    }
    raw.write(reinterpret_cast<const char *>(rgba.data()), static_cast<std::streamsize>(rgba.size()));
    if (!raw) {
      log_event("debug frame raw file write failed path=\"" + raw_path.u8string() + "\"");
      return;
    }
    dumped_frames = next_index;
    std::ostringstream metadata;
    metadata << "{\"capturedAt\":\"" << timestamp_utc()
             << "\",\"session\":\"" << json_escape(session_id) << "\""
             << ",\"index\":" << dumped_frames
             << ",\"senderFrame\":" << sender_frame
             << ",\"width\":" << width
             << ",\"height\":" << height
             << ",\"format\":\"rgba8\""
             << ",\"rawPath\":\"" << json_escape(raw_path.u8string()) << "\""
             << ",\"frameStats\":";
    write_frame_stats_json(metadata, stats);
    metadata << "}";
    std::ofstream json(json_path);
    if (json) {
      json << metadata.str() << "\n";
    }
    if (frames_jsonl) {
      frames_jsonl << metadata.str() << "\n";
      frames_jsonl.flush();
    }
    log_event("debug frame dumped index=" + std::to_string(dumped_frames) +
              " sender_frame=" + std::to_string(sender_frame) +
              " stats=\"" + format_frame_stats(stats) + "\"");
  }
};

bool write_png_wic(const std::filesystem::path &path, unsigned int width, unsigned int height,
                   const std::vector<unsigned char> &rgba, std::string *error) {
  IWICImagingFactory *factory = nullptr;
  IWICBitmapEncoder *encoder = nullptr;
  IWICBitmapFrameEncode *frame = nullptr;
  IWICStream *stream = nullptr;
  bool com_initialized = false;
  HRESULT hr = CoInitializeEx(nullptr, COINIT_MULTITHREADED);
  if (SUCCEEDED(hr)) {
    com_initialized = true;
  } else if (hr != RPC_E_CHANGED_MODE) {
    *error = "CoInitializeEx failed";
    return false;
  }
  auto cleanup = [&]() {
    if (frame) frame->Release();
    if (encoder) encoder->Release();
    if (stream) stream->Release();
    if (factory) factory->Release();
    if (com_initialized) CoUninitialize();
  };
  hr = CoCreateInstance(CLSID_WICImagingFactory, nullptr, CLSCTX_INPROC_SERVER,
                        IID_PPV_ARGS(&factory));
  if (FAILED(hr)) {
    cleanup();
    *error = "WIC factory creation failed";
    return false;
  }
  hr = factory->CreateStream(&stream);
  if (FAILED(hr)) {
    cleanup();
    *error = "WIC stream creation failed";
    return false;
  }
  hr = stream->InitializeFromFilename(path.wstring().c_str(), GENERIC_WRITE);
  if (FAILED(hr)) {
    cleanup();
    *error = "PNG output file could not be opened";
    return false;
  }
  hr = factory->CreateEncoder(GUID_ContainerFormatPng, nullptr, &encoder);
  if (FAILED(hr) || FAILED(encoder->Initialize(stream, WICBitmapEncoderNoCache))) {
    cleanup();
    *error = "PNG encoder initialization failed";
    return false;
  }
  hr = encoder->CreateNewFrame(&frame, nullptr);
  if (FAILED(hr) || FAILED(frame->Initialize(nullptr)) || FAILED(frame->SetSize(width, height))) {
    cleanup();
    *error = "PNG frame initialization failed";
    return false;
  }
  WICPixelFormatGUID format = GUID_WICPixelFormat32bppBGRA;
  hr = frame->SetPixelFormat(&format);
  if (FAILED(hr)) {
    cleanup();
    *error = "PNG encoder pixel format setup failed";
    return false;
  }
  std::vector<BYTE> encoded;
  size_t stride_bytes = 0;
  size_t encoded_size = 0;
  if (format == GUID_WICPixelFormat32bppBGRA) {
    if (!checked_multiply_size(static_cast<size_t>(width), kBytesPerRgbaPixel, &stride_bytes) ||
        !checked_multiply_size(stride_bytes, static_cast<size_t>(height), &encoded_size)) {
      cleanup();
      *error = "PNG encoder size calculation overflowed";
      return false;
    }
    encoded.resize(encoded_size);
    for (size_t i = 0; i + 3 < rgba.size(); i += 4) {
      encoded[i] = rgba[i + 2];
      encoded[i + 1] = rgba[i + 1];
      encoded[i + 2] = rgba[i];
      encoded[i + 3] = rgba[i + 3];
    }
  } else if (format == GUID_WICPixelFormat32bppPBGRA) {
    if (!checked_multiply_size(static_cast<size_t>(width), kBytesPerRgbaPixel, &stride_bytes) ||
        !checked_multiply_size(stride_bytes, static_cast<size_t>(height), &encoded_size)) {
      cleanup();
      *error = "PNG encoder size calculation overflowed";
      return false;
    }
    encoded.resize(encoded_size);
    for (size_t i = 0; i + 3 < rgba.size(); i += 4) {
      const unsigned int alpha = rgba[i + 3];
      encoded[i] = static_cast<BYTE>((static_cast<unsigned int>(rgba[i + 2]) * alpha + 127) / 255);
      encoded[i + 1] = static_cast<BYTE>((static_cast<unsigned int>(rgba[i + 1]) * alpha + 127) / 255);
      encoded[i + 2] = static_cast<BYTE>((static_cast<unsigned int>(rgba[i]) * alpha + 127) / 255);
      encoded[i + 3] = rgba[i + 3];
    }
  } else if (format == GUID_WICPixelFormat24bppBGR) {
    if (!checked_multiply_size(static_cast<size_t>(width), 3, &stride_bytes) ||
        !checked_multiply_size(stride_bytes, static_cast<size_t>(height), &encoded_size)) {
      cleanup();
      *error = "PNG encoder size calculation overflowed";
      return false;
    }
    encoded.resize(encoded_size);
    for (size_t src = 0, dst = 0; src + 3 < rgba.size() && dst + 2 < encoded.size(); src += 4, dst += 3) {
      encoded[dst] = rgba[src + 2];
      encoded[dst + 1] = rgba[src + 1];
      encoded[dst + 2] = rgba[src];
    }
  } else {
    cleanup();
    *error = "PNG encoder does not support required pixel format";
    return false;
  }
  if (stride_bytes > std::numeric_limits<UINT>::max() ||
      encoded_size > std::numeric_limits<UINT>::max()) {
    cleanup();
    *error = "PNG encoder size exceeds supported range";
    return false;
  }
  const UINT stride = static_cast<UINT>(stride_bytes);
  const UINT size = static_cast<UINT>(encoded_size);
  hr = frame->WritePixels(height, stride, size, encoded.data());
  if (FAILED(hr) || FAILED(frame->Commit()) || FAILED(encoder->Commit())) {
    cleanup();
    *error = "PNG writing failed";
    return false;
  }
  cleanup();
  return true;
}

constexpr char kCollageOutput[] = "ClipForVRChat Collage";

using spout_capture::sender_matches_requested;

bool receiver_matches(SPOUTHANDLE spout, const std::string &requested) {
  const char *connected = spout->GetSenderName();
  return connected && sender_matches_requested(connected, requested);
}

bool usable_sender(SPOUTHANDLE spout, const std::string &name) {
  unsigned int width = 0, height = 0;
  HANDLE handle = nullptr;
  DWORD format = 0;
  size_t pixels = 0, bytes = 0;
  std::string error;
  return spout->GetSenderInfo(name.c_str(), width, height, handle, format) &&
         handle && validate_sender_dimensions(width, height, &pixels, &bytes, &error);
}

std::vector<SenderInfo> sorted_senders(SPOUTHANDLE spout, const std::string &requested) {
  auto sender_names = spout->GetSenderList();
  const auto available = [spout](const std::string &name) { return usable_sender(spout, name); };
  spout_capture::include_vrchat_senders(sender_names, available);
  spout_capture::include_requested_sender(sender_names, requested, kCollageOutput, available);
  std::sort(sender_names.begin(), sender_names.end());
  std::vector<SenderInfo> senders;
  senders.reserve(sender_names.size());
  for (const auto &name : sender_names) {
    if (lower_copy(name).find(lower_copy(kCollageOutput)) == 0) continue;
    SenderInfo info;
    info.name = name;
    unsigned int width = 0;
    unsigned int height = 0;
    HANDLE handle = nullptr;
    DWORD format = 0;
    char host_path[MAX_PATH] = {};
    spout->GetSenderInfo(name.c_str(), width, height, handle, format);
    spout->GetHostPath(name.c_str(), host_path, MAX_PATH);
    info.width = width;
    info.height = height;
    info.host_path = host_path;
    senders.push_back(std::move(info));
  }
  return senders;
}

struct SenderSelection {
  std::string name;
  std::string code;
  std::string message;
  std::vector<SenderInfo> senders;
};

SenderSelection choose_sender(SPOUTHANDLE spout, const std::string &requested) {
  SenderSelection selection;
  selection.senders = sorted_senders(spout, requested);
  if (!requested.empty()) {
    for (const auto &sender : selection.senders) {
      if (sender_matches_requested(sender.name, requested)) {
        selection.name = sender.name;
        return selection;
      }
    }
    selection.code = "sender_not_found";
    selection.message = "指定されたSpout senderが見つかりません。候補一覧を確認してください。";
    return selection;
  }
  if (selection.senders.empty()) {
    selection.code = "sender_not_found";
    selection.message = "Spout senderがありません。VRChatでStream Cameraを起動してください。";
    return selection;
  }
  if (selection.senders.size() == 1) {
    selection.name = selection.senders[0].name;
    return selection;
  }
  std::vector<SenderInfo> auto_candidates;
  for (const auto &sender : selection.senders) {
    std::string lower = lower_copy(sender.name);
    if (lower.find("vrchat") != std::string::npos || lower.find("stream") != std::string::npos ||
        spout_capture::is_vrchat_sender(sender.name)) {
      auto_candidates.push_back(sender);
    }
  }
  if (auto_candidates.size() == 1) {
    selection.name = auto_candidates[0].name;
    return selection;
  }
  selection.code = "sender_ambiguous";
  selection.message = "複数のSpout senderがあり自動選択できません。sender名を選択してください。";
  if (!auto_candidates.empty()) {
    selection.senders = std::move(auto_candidates);
  }
  return selection;
}

SenderSelection wait_for_sender(SPOUTHANDLE spout, const std::string &requested,
                                std::chrono::steady_clock::time_point deadline) {
  SenderSelection selection;
  while (std::chrono::steady_clock::now() < deadline) {
    selection = choose_sender(spout, requested);
    if (!selection.name.empty()) {
      return selection;
    }
    if (selection.code != "sender_not_found") {
      return selection;
    }
    std::this_thread::sleep_for(std::chrono::milliseconds(100));
  }
  selection = choose_sender(spout, requested);
  if (!selection.name.empty() || selection.code != "sender_not_found") {
    return selection;
  }
  if (requested.empty()) {
    selection.message = "Spout senderがありません。VRChatでStream Cameraを起動し、SpoutがONになるまで待ちましたが検出できませんでした。";
  } else {
    selection.message = "指定されたSpout senderが見つかりません。VRChatでStream Cameraを起動し、sender名を確認してください。";
  }
  return selection;
}

int list_senders(SPOUTHANDLE spout, const std::string &requested) {
  auto senders = sorted_senders(spout, requested);
  std::cout << "{\"ok\":true,\"senders\":";
  write_senders_json(std::cout, senders);
  std::cout << "}\n";
  return 0;
}

struct DiagnoseSummary {
  int samples = 0;
  int sender_samples = 0;
  int empty_sender_samples = 0;
  int ambiguous_sender_samples = 0;
  int receive_attempts = 0;
  int receive_successes = 0;
  int receiver_updates = 0;
  int valid_frames = 0;
  int blank_frames = 0;
  int64_t first_frame = -1;
  int64_t last_frame = -1;
  bool frame_advanced = false;
  std::string sender_name;
  unsigned int width = 0;
  unsigned int height = 0;
  FrameStats last_stats;
  bool output_requested = false;
  bool output_written = false;
  std::string output_path;
  std::string output_error;
};

std::string diagnose_code(const DiagnoseSummary &summary) {
  if (summary.valid_frames > 0) {
    return "diagnose_success";
  }
  if (summary.receive_successes > 0) {
    return "diagnose_blank_frame";
  }
  if (summary.frame_advanced) {
    return "diagnose_receive_stalled";
  }
  if (summary.sender_samples > 0) {
    return "diagnose_no_new_frame";
  }
  if (summary.ambiguous_sender_samples > 0) {
    return "diagnose_sender_ambiguous";
  }
  return "diagnose_no_sender";
}

std::string diagnose_message(const std::string &code) {
  if (code == "diagnose_success") {
    return "診断中に有効なSpout映像フレームを確認しました。";
  }
  if (code == "diagnose_blank_frame") {
    return "Spoutフレームは受信できましたが、診断中は有効な映像になりませんでした。";
  }
  if (code == "diagnose_receive_stalled") {
    return "Spout senderのフレーム番号は進みましたが、画像を受信できませんでした。";
  }
  if (code == "diagnose_no_new_frame") {
    return "Spout senderは見つかりましたが、診断中に新しいフレームを確認できませんでした。";
  }
  if (code == "diagnose_sender_ambiguous") {
    return "複数のSpout senderがあり、自動選択できませんでした。";
  }
  return "診断中にSpout senderを検出できませんでした。";
}

void write_diagnose_summary_json(std::ostream &out, const DiagnoseSummary &summary,
                                 const Options &options, const std::string &code,
                                 const std::filesystem::path &timeline_path,
                                 const std::filesystem::path &summary_path,
                                 int debug_frames) {
  out << "{\"ok\":true"
      << ",\"code\":\"" << json_escape(code) << "\""
      << ",\"message\":\"" << json_escape(diagnose_message(code)) << "\""
      << ",\"debugDir\":\"" << json_escape(options.debug_dir.u8string()) << "\""
      << ",\"durationMs\":" << options.duration_ms
      << ",\"intervalMs\":" << options.interval_ms
      << ",\"samples\":" << summary.samples
      << ",\"senderName\":\"" << json_escape(summary.sender_name) << "\""
      << ",\"senderSamples\":" << summary.sender_samples
      << ",\"emptySenderSamples\":" << summary.empty_sender_samples
      << ",\"ambiguousSenderSamples\":" << summary.ambiguous_sender_samples
      << ",\"width\":" << summary.width
      << ",\"height\":" << summary.height
      << ",\"firstFrame\":" << summary.first_frame
      << ",\"lastFrame\":" << summary.last_frame
      << ",\"frameAdvanced\":" << (summary.frame_advanced ? "true" : "false")
      << ",\"receiveAttempts\":" << summary.receive_attempts
      << ",\"receiveSuccesses\":" << summary.receive_successes
      << ",\"receiverUpdates\":" << summary.receiver_updates
      << ",\"validFrames\":" << summary.valid_frames
      << ",\"blankFrames\":" << summary.blank_frames
      << ",\"lastFrameStats\":";
  write_frame_stats_json(out, summary.last_stats);
  out << ",\"outputRequested\":" << (summary.output_requested ? "true" : "false")
      << ",\"outputWritten\":" << (summary.output_written ? "true" : "false")
      << ",\"outputPath\":\"" << json_escape(summary.output_path) << "\""
      << ",\"outputError\":\"" << json_escape(summary.output_error) << "\""
      << ",\"timelinePath\":\"" << json_escape(timeline_path.u8string()) << "\""
      << ",\"summaryPath\":\"" << json_escape(summary_path.u8string()) << "\""
      << ",\"debugFrames\":" << debug_frames
      << "}";
}

int diagnose(SPOUTHANDLE spout, const Options &options) {
  DebugRecorder debug;
  std::string debug_error;
  debug.start(options, &debug_error);
  if (!debug_error.empty()) {
    print_error("debug_record_error", "Spout debug録画の準備に失敗しました: " + debug_error);
    return 6;
  }
  const std::filesystem::path timeline_path = options.debug_dir / "diagnose.jsonl";
  const std::filesystem::path summary_path = options.debug_dir / "diagnose-summary.json";
  std::ofstream timeline(timeline_path, std::ios::app);
  if (!timeline) {
    print_error("debug_record_error", "Spout diagnose timelineを開けませんでした: " + timeline_path.u8string());
    return 6;
  }

  DiagnoseSummary summary;
  summary.output_requested = !options.output.empty();
  if (summary.output_requested) {
    summary.output_path = options.output.u8string();
  }
  std::vector<unsigned char> pixels;
  unsigned int width = 0;
  unsigned int height = 0;
  HANDLE handle = nullptr;
  DWORD format = 0;
  std::string receiver_name;
  const auto started = std::chrono::steady_clock::now();
  const auto deadline = started + std::chrono::milliseconds(options.duration_ms);

  while (std::chrono::steady_clock::now() < deadline) {
    const auto now = std::chrono::steady_clock::now();
    const int64_t elapsed_ms = std::chrono::duration_cast<std::chrono::milliseconds>(now - started).count();
    SenderSelection selection = choose_sender(spout, options.sender);
    summary.samples++;
    if (selection.senders.empty()) {
      summary.empty_sender_samples++;
    }
    if (selection.code == "sender_ambiguous") {
      summary.ambiguous_sender_samples++;
    }

    bool receive_attempted = false;
    bool receive_ok = false;
    bool receiver_updated = false;
    FrameStats stats;
    int64_t sender_frame = -1;
    std::string frame_state = "no_sender";
    width = 0;
    height = 0;
    handle = nullptr;
    format = 0;
    if (!selection.name.empty()) {
      summary.sender_samples++;
      if (receiver_name != selection.name) {
        spout->SetReceiverName(selection.name.c_str());
        receiver_name = selection.name;
        debug.log_event("diagnose sender selected name=\"" + selection.name + "\"");
      }
      summary.sender_name = selection.name;
      sender_frame = spout->GetSenderFrame();
      if (summary.first_frame < 0) {
        summary.first_frame = sender_frame;
      } else if (sender_frame != summary.last_frame) {
        summary.frame_advanced = true;
      }
      summary.last_frame = sender_frame;

      if (!spout->GetSenderInfo(selection.name.c_str(), width, height, handle, format)) {
        width = height = 0;
      }
      summary.width = width;
      summary.height = height;
      if (width > 0 && height > 0) {
        [[maybe_unused]] size_t pixel_count = 0;
        size_t rgba_bytes = 0;
        std::string dimension_error;
        if (!validate_sender_dimensions(width, height, &pixel_count, &rgba_bytes, &dimension_error)) {
          print_sender_dimension_error("sender_dimension_error", dimension_error, selection.name,
                                       width, height, selection.senders);
          return 3;
        }
        pixels.assign(rgba_bytes, 0);
        receive_attempted = true;
        summary.receive_attempts++;
        if (spout->ReceiveImage(pixels.data(), GL_RGBA, false, 0)) {
          if (spout->IsUpdated()) {
            receiver_updated = true;
            summary.receiver_updates++;
            frame_state = "receiver_updated";
            debug.log_event("diagnose receiver updated sender_frame=" + std::to_string(sender_frame));
          } else if (!receiver_matches(spout, selection.name)) {
            frame_state = "sender_mismatch";
          } else {
            receive_ok = true;
            summary.receive_successes++;
            stats = analyze_rgba_frame(pixels, width, height);
            summary.last_stats = stats;
            debug.dump_frame(pixels, width, height, sender_frame, stats);
            if (is_blank_frame(stats)) {
              summary.blank_frames++;
              frame_state = "blank";
            } else {
              summary.valid_frames++;
              frame_state = "valid";
              if (summary.output_requested && !summary.output_written && summary.output_error.empty()) {
                std::error_code ec;
                if (!options.output.parent_path().empty()) {
                  std::filesystem::create_directories(options.output.parent_path(), ec);
                }
                if (ec) {
                  summary.output_error = "output directory could not be created: " + ec.message();
                  debug.log_event("diagnose output directory error=\"" + summary.output_error + "\"");
                } else {
                  std::vector<unsigned char> output_pixels = pixels;
                  force_opaque_alpha(output_pixels);
                  std::string write_error;
                  if (write_png_wic(options.output, width, height, output_pixels, &write_error)) {
                    summary.output_written = true;
                    debug.log_event("diagnose output written path=\"" + options.output.u8string() + "\"");
                  } else {
                    summary.output_error = write_error;
                    debug.log_event("diagnose output write failed error=\"" + write_error + "\"");
                  }
                }
              }
            }
          }
        } else {
          frame_state = "receive_failed";
        }
      } else {
        frame_state = "zero_size_sender";
      }
    } else if (!selection.code.empty()) {
      frame_state = selection.code;
    }

    timeline << "{\"capturedAt\":\"" << timestamp_utc()
             << "\",\"elapsedMs\":" << elapsed_ms
             << ",\"senders\":";
    write_senders_json(timeline, selection.senders);
    timeline << ",\"selectedSender\":\"" << json_escape(selection.name) << "\""
             << ",\"senderFound\":" << (!selection.name.empty() ? "true" : "false")
             << ",\"width\":" << width
             << ",\"height\":" << height
             << ",\"senderFrame\":" << sender_frame
             << ",\"frameAdvanced\":" << (summary.frame_advanced ? "true" : "false")
             << ",\"receiveAttempted\":" << (receive_attempted ? "true" : "false")
             << ",\"receiveOK\":" << (receive_ok ? "true" : "false")
             << ",\"receiverUpdated\":" << (receiver_updated ? "true" : "false")
             << ",\"frameState\":\"" << json_escape(frame_state) << "\""
             << ",\"outputWritten\":" << (summary.output_written ? "true" : "false")
             << ",\"frameStats\":";
    write_frame_stats_json(timeline, stats);
    timeline << "}\n";
    timeline.flush();

    const auto next_tick = now + std::chrono::milliseconds(options.interval_ms);
    if (next_tick < deadline) {
      std::this_thread::sleep_until(next_tick);
    } else {
      break;
    }
  }

  const std::string code = diagnose_code(summary);
  std::ofstream summary_file(summary_path);
  if (summary_file) {
    write_diagnose_summary_json(summary_file, summary, options, code, timeline_path, summary_path, debug.dumped_frames);
    summary_file << "\n";
  } else {
    debug.log_event("diagnose summary file open failed path=\"" + summary_path.u8string() + "\"");
  }
  debug.log_event("diagnose complete code=\"" + code +
                  "\" samples=" + std::to_string(summary.samples) +
                  " sender_samples=" + std::to_string(summary.sender_samples) +
                  " receive_successes=" + std::to_string(summary.receive_successes) +
                  " receiver_updates=" + std::to_string(summary.receiver_updates) +
                  " valid_frames=" + std::to_string(summary.valid_frames) +
                  " blank_frames=" + std::to_string(summary.blank_frames));
  write_diagnose_summary_json(std::cout, summary, options, code, timeline_path, summary_path, debug.dumped_frames);
  std::cout << "\n";
  return 0;
}

int capture(SPOUTHANDLE spout, const Options &options) {
  DebugRecorder debug;
  std::string debug_error;
  debug.start(options, &debug_error);
  if (!debug_error.empty()) {
    print_error("debug_record_error", "Spout debug録画の準備に失敗しました: " + debug_error);
    return 6;
  }
  auto deadline = std::chrono::steady_clock::now() + std::chrono::milliseconds(options.timeout_ms);
  SenderSelection selection = wait_for_sender(spout, options.sender, deadline);
  if (selection.name.empty()) {
    debug.log_event("sender selection failed code=\"" + selection.code + "\" message=\"" + selection.message + "\"");
    print_error(selection.code.empty() ? "sender_not_selected" : selection.code,
                selection.message, selection.senders);
    return 2;
  }
  debug.log_event("sender selected name=\"" + selection.name + "\"");
  spout->SetReceiverName(selection.name.c_str());
  std::vector<unsigned char> pixels;
  unsigned int width = 0;
  unsigned int height = 0;
  HANDLE handle = nullptr;
  DWORD format = 0;
  CaptureObservation observation;
  while (std::chrono::steady_clock::now() < deadline) {
    const int64_t current_frame = spout->GetSenderFrame();
    if (observation.first_sender_frame < 0) {
      observation.first_sender_frame = current_frame;
    } else if (current_frame != observation.last_sender_frame) {
      observation.saw_frame_advance = true;
    }
    observation.last_sender_frame = current_frame;

    if (!spout->GetSenderInfo(selection.name.c_str(), width, height, handle, format) ||
        width == 0 || height == 0) {
      debug.log_event("sender info unavailable or zero size sender_frame=" + std::to_string(current_frame));
      std::this_thread::sleep_for(std::chrono::milliseconds(30));
      continue;
    }

    [[maybe_unused]] size_t pixel_count = 0;
    size_t rgba_bytes = 0;
    std::string dimension_error;
    if (!validate_sender_dimensions(width, height, &pixel_count, &rgba_bytes, &dimension_error)) {
      debug.log_event("sender dimension validation failed error=\"" + dimension_error + "\"");
      print_sender_dimension_error("sender_dimension_error", dimension_error, selection.name,
                                   width, height, selection.senders);
      return 3;
    }

    pixels.assign(rgba_bytes, 0);
    observation.receive_attempts++;
    if (spout->ReceiveImage(pixels.data(), GL_RGBA, false, 0)) {
      if (spout->IsUpdated()) {
        debug.log_event("receiver updated sender_frame=" + std::to_string(current_frame));
        std::this_thread::sleep_for(std::chrono::milliseconds(30));
        continue;
      }
      if (!receiver_matches(spout, selection.name)) {
        std::this_thread::sleep_for(std::chrono::milliseconds(30));
        continue;
      }
      observation.saw_receive_success = true;
      observation.receive_successes++;
      observation.last_received_frame = current_frame;
      observation.last_stats = analyze_rgba_frame(pixels, width, height);
      debug.dump_frame(pixels, width, height, current_frame, observation.last_stats);
      if (!is_blank_frame(observation.last_stats)) {
        observation.saw_non_blank_frame = true;
        debug.log_event("valid non blank frame found sender_frame=" + std::to_string(current_frame) +
                        " stats=\"" + format_frame_stats(observation.last_stats) + "\"");
        force_opaque_alpha(pixels);
        break;
      }
    } else {
      debug.log_event("ReceiveImage returned false sender_frame=" + std::to_string(current_frame));
    }
    std::this_thread::sleep_for(std::chrono::milliseconds(30));
  }

  const CaptureFrameState state = classify_capture_frame_state(observation);
  if (state != CaptureFrameState::ValidFrame) {
    debug.log_event("capture failed state=\"" + std::string(capture_frame_state_code(state)) +
                    "\" attempts=" + std::to_string(observation.receive_attempts) +
                    " successes=" + std::to_string(observation.receive_successes) +
                    " first_frame=" + std::to_string(observation.first_sender_frame) +
                    " last_frame=" + std::to_string(observation.last_sender_frame) +
                    " dumped_frames=" + std::to_string(debug.dumped_frames));
    print_capture_error(capture_frame_state_code(state), capture_frame_state_message(state),
                        selection.name, width, height, observation, observation.last_stats,
                        selection.senders, debug.enabled ? debug.dir.u8string() : "", debug.dumped_frames);
    return 3;
  }

  std::error_code ec;
  if (!options.output.parent_path().empty()) {
    std::filesystem::create_directories(options.output.parent_path(), ec);
    if (ec) {
      print_error("output_directory_error", "出力フォルダを作成できません: " + ec.message());
      return 4;
    }
  }
  std::string write_error;
  if (!write_png_wic(options.output, width, height, pixels, &write_error)) {
    debug.log_event("png write failed error=\"" + write_error + "\"");
    print_error("png_write_error", write_error);
    return 5;
  }
  const std::string timestamp = timestamp_utc();
  debug.log_event("capture success output=\"" + options.output.u8string() + "\" dumped_frames=" + std::to_string(debug.dumped_frames));
  std::cout << "{\"ok\":true,\"senderName\":\"" << json_escape(selection.name)
            << "\",\"width\":" << width << ",\"height\":" << height
            << ",\"frame\":" << observation.last_sender_frame
            << ",\"capturedAt\":\"" << timestamp << "\",\"outputPath\":\""
            << json_escape(options.output.u8string()) << "\"";
  if (debug.enabled) {
    std::cout << ",\"debugDir\":\"" << json_escape(debug.dir.u8string())
              << "\",\"debugFrames\":" << debug.dumped_frames;
  }
  std::cout << "}\n";
  return 0;
}

struct CaptureSessionFrame {
  int index = 0;
  std::vector<unsigned char> pixels;
  unsigned int width = 0;
  unsigned int height = 0;
  CaptureObservation observation;
  FrameStats stats;
  std::string captured_at;
};

void write_capture_session_response(bool ok, const std::string &event, int index,
                                    const std::string &code, const std::string &message,
                                    const std::string &sender_name, unsigned int width,
                                    unsigned int height, const CaptureObservation &observation,
                                    const FrameStats &stats, const std::string &captured_at,
                                    const std::string &output_path, bool same_as_first = false,
                                    bool stable_layout = false) {
  std::cout << "{\"ok\":" << (ok ? "true" : "false")
            << ",\"event\":\"" << json_escape(event) << "\""
            << ",\"index\":" << index;
  if (same_as_first) std::cout << ",\"sameAsFirst\":true";
  if (stable_layout) std::cout << ",\"stableLayout\":true";
  if (!code.empty()) {
    std::cout << ",\"code\":\"" << json_escape(code) << "\"";
  }
  if (!message.empty()) {
    std::cout << ",\"message\":\"" << json_escape(message) << "\"";
  }
  if (!sender_name.empty()) {
    std::cout << ",\"senderName\":\"" << json_escape(sender_name) << "\"";
  }
  if (width > 0 && height > 0) {
    std::cout << ",\"width\":" << width << ",\"height\":" << height;
  }
  if (observation.last_sender_frame >= 0) {
    std::cout << ",\"frame\":" << observation.last_sender_frame
              << ",\"frameState\":\"" << capture_frame_state_code(classify_capture_frame_state(observation)) << "\""
              << ",\"receiveAttempts\":" << observation.receive_attempts
              << ",\"receiveSuccesses\":" << observation.receive_successes
              << ",\"firstFrame\":" << observation.first_sender_frame
              << ",\"lastReceivedFrame\":" << observation.last_received_frame
              << ",\"frameStats\":{\"samples\":" << stats.samples
              << ",\"mean\":" << stats.mean
              << ",\"stddev\":" << stats.stddev
              << ",\"nearWhiteRatio\":" << stats.near_white_ratio
              << ",\"nearBlackRatio\":" << stats.near_black_ratio
              << ",\"transparentRatio\":" << stats.transparent_ratio << "}"
              << ",\"frameStatsText\":\"" << json_escape(format_frame_stats(stats)) << "\"";
  }
  if (!captured_at.empty()) {
    std::cout << ",\"capturedAt\":\"" << json_escape(captured_at) << "\"";
  }
  if (!output_path.empty()) {
    std::cout << ",\"outputPath\":\"" << json_escape(output_path) << "\"";
  }
  std::cout << "}\n" << std::flush;
}

int capture_session(SPOUTHANDLE spout, const Options &options) {
  DebugRecorder debug;
  std::string debug_error;
  debug.start(options, &debug_error);
  if (!debug_error.empty()) {
    print_error("debug_record_error", "Spout debug録画の準備に失敗しました: " + debug_error);
    std::cout << std::flush;
    return 6;
  }

  const auto sender_deadline = std::chrono::steady_clock::now() + std::chrono::milliseconds(options.timeout_ms);
  SenderSelection selection = wait_for_sender(spout, options.sender, sender_deadline);
  if (selection.name.empty()) {
    print_error(selection.code.empty() ? "sender_not_selected" : selection.code,
                selection.message, selection.senders);
    std::cout << std::flush;
    return 2;
  }

  std::error_code create_error;
  std::filesystem::create_directories(options.output_dir, create_error);
  if (create_error) {
    print_error("output_directory_error", "出力フォルダを作成できません: " + create_error.message());
    std::cout << std::flush;
    return 4;
  }

  spout->SetReceiverName(selection.name.c_str());
  std::cout << "{\"ok\":true,\"event\":\"ready\",\"senderName\":\""
            << json_escape(selection.name) << "\"}\n" << std::flush;

  std::vector<CaptureSessionFrame> frames;
  size_t session_rgba_bytes = 0;
  int request_index = 0;
  // Both OpenGL PBO and DirectX CPU staging now have one frame of latency.
  spout->SetBuffers(2);
  std::string command;
  while (std::getline(std::cin, command)) {
    if (!command.empty() && command.back() == '\r') {
      command.pop_back();
    }
    const bool warmup = command == "warmup";
    if (warmup || command == "capture") {
      if (!warmup) {
        request_index++;
      }
      const std::string response_event = warmup ? "warmed" : "captured";
      spout_capture::CaptureFreshnessGate freshness;
      CaptureSessionFrame frame;
      frame.index = warmup ? 0 : request_index;
      bool warmed_dark = false;
      const auto deadline = std::chrono::steady_clock::now() + std::chrono::milliseconds(options.timeout_ms);
      HANDLE handle = nullptr;
      DWORD format = 0;
      std::string capture_error_code;
      std::string capture_error_message;
      while (std::chrono::steady_clock::now() < deadline) {
        if (!spout->GetSenderInfo(selection.name.c_str(), frame.width, frame.height, handle, format) ||
            frame.width == 0 || frame.height == 0) {
          freshness = {};
          std::this_thread::sleep_for(std::chrono::milliseconds(1));
          continue;
        }

        [[maybe_unused]] size_t pixel_count = 0;
        size_t rgba_bytes = 0;
        std::string dimension_error;
        if (!validate_sender_dimensions(frame.width, frame.height, &pixel_count, &rgba_bytes, &dimension_error)) {
          capture_error_code = "sender_dimension_error";
          capture_error_message = dimension_error;
          frame.pixels.clear();
          break;
        }

        if (frame.pixels.size() != rgba_bytes) {
          frame.pixels.assign(rgba_bytes, 0);
        }
        // ReceiveImage can return connected=true without copying pixels.
        std::fill(frame.pixels.begin(), frame.pixels.end(), 0);
        frame.observation.receive_attempts++;
        if (spout->ReceiveImage(frame.pixels.data(), GL_RGBA, false, 0)) {
          if (spout->IsUpdated() || !receiver_matches(spout, selection.name)) {
            freshness = {};
            std::this_thread::sleep_for(std::chrono::milliseconds(1));
            continue;
          }
          const int64_t current_frame = spout->GetSenderFrame();
          if (frame.observation.first_sender_frame < 0) {
            frame.observation.first_sender_frame = current_frame;
          } else if (current_frame != frame.observation.last_sender_frame) {
            frame.observation.saw_frame_advance = true;
          }
          frame.observation.last_sender_frame = current_frame;

          frame.observation.saw_receive_success = true;
          frame.observation.receive_successes++;
          frame.observation.last_received_frame = current_frame;
          frame.stats = analyze_rgba_frame(frame.pixels, frame.width, frame.height);
          frame.observation.last_stats = frame.stats;
          debug.dump_frame(frame.pixels, frame.width, frame.height, current_frame, frame.stats);
          const bool blank = is_blank_frame(frame.stats);
          const bool dark_preview = warmup && blank && spout_capture::is_dark_warmup(frame.stats);
          if ((!blank || dark_preview) && freshness.accept(current_frame, spout->IsFrameNew())) {
            warmed_dark = dark_preview;
            frame.observation.saw_non_blank_frame = !blank;
            if (!warmup) {
              force_opaque_alpha(frame.pixels);
            }
            frame.captured_at = timestamp_utc();
            break;
          }
        }
        std::this_thread::sleep_for(std::chrono::milliseconds(1));
      }

      if (!frame.observation.saw_non_blank_frame && !warmed_dark) {
        if (capture_error_code.empty()) {
          const CaptureFrameState state = classify_capture_frame_state(frame.observation);
          capture_error_code = capture_frame_state_code(state);
          capture_error_message = capture_frame_state_message(state);
        }
        write_capture_session_response(false, response_event, frame.index,
                                       capture_error_code, capture_error_message,
                                       selection.name, frame.width, frame.height, frame.observation,
                                       frame.stats, {}, {});
        continue;
      }
      debug.log_event(std::string(warmup ? "warmup" : "capture") +
                      " freshness boundary=" + std::to_string(freshness.boundary) +
                      " accepted_update=" + std::to_string(frame.observation.last_sender_frame));
      if (warmup) {
        write_capture_session_response(true, "warmed", 0, {}, {}, selection.name,
                                       frame.width, frame.height, frame.observation, frame.stats,
                                       frame.captured_at, {});
        continue;
      }
      if (frame.pixels.size() > kMaxCaptureSessionRgbaBytes - session_rgba_bytes) {
        write_capture_session_response(false, "captured", frame.index, "session_memory_limit",
                                       "Spout sessionの一時フレーム容量が上限を超えました。構図数または解像度を減らしてください。",
                                       selection.name, frame.width, frame.height, frame.observation,
                                       frame.stats, {}, {});
        continue;
      }
      session_rgba_bytes += frame.pixels.size();
      frames.push_back(std::move(frame));
      const CaptureSessionFrame &stored = frames.back();
      const auto &first = frames.front();
      bool stable_layout = false;
      const bool same_as_first = frames.size() > 1 && first.width == stored.width &&
          first.height == stored.height &&
          spout_capture::same_view(first.pixels, stored.pixels, stored.width, stored.height, &stable_layout);
      write_capture_session_response(true, "captured", stored.index, {}, {}, selection.name,
                                     stored.width, stored.height, stored.observation, stored.stats,
                                     stored.captured_at, {}, same_as_first, stable_layout);
      continue;
    }

    if (command == "finish") {
      bool write_success = true;
      for (const auto &frame : frames) {
        std::ostringstream filename;
        filename << "frame-" << std::setfill('0') << std::setw(4) << frame.index << ".png";
        const std::filesystem::path output_path = options.output_dir / filename.str();
        std::string write_error;
        if (!write_png_wic(output_path, frame.width, frame.height, frame.pixels, &write_error)) {
          write_success = false;
          write_capture_session_response(false, "written", frame.index, "png_write_error", write_error,
                                         selection.name, frame.width, frame.height, frame.observation,
                                         frame.stats, frame.captured_at, {});
          continue;
        }
        write_capture_session_response(true, "written", frame.index, {}, {}, selection.name,
                                       frame.width, frame.height, frame.observation, frame.stats,
                                       frame.captured_at, output_path.u8string());
      }
      std::cout << "{\"ok\":" << (write_success ? "true" : "false")
                << ",\"event\":\"complete\",\"count\":" << frames.size()
                << ",\"requested\":" << request_index << "}\n" << std::flush;
      return write_success ? 0 : 5;
    }

    std::cout << "{\"ok\":false,\"event\":\"command\",\"code\":\"invalid_command\",\"message\":\"warmup、captureまたはfinishを指定してください。\"}\n" << std::flush;
  }

  print_error("session_input_closed", "finish前にSpout sessionの入力が閉じられました。");
  std::cout << std::flush;
  return 7;
}

// One persistent helper per source. The Go host requests all sources in parallel.
// Binary pipes carry little-endian dimensions, receive time (Unix ms), and RGBA.
// A Clip-managed fixed Dolly may request a 0 x 0 header for sustained
// opaque black, with NO pixels. All other callers keep the normal timeout.
int collage_pipe(SPOUTHANDLE spout, bool output) {
  _setmode(_fileno(stdin), _O_BINARY);
  _setmode(_fileno(stdout), _O_BINARY);
  spout->DisableSpoutLog();
  if (!spout->CreateOpenGL()) return 2;
  std::vector<unsigned char> pixels;
  unsigned int width = 0, height = 0;
  size_t count = 0, bytes = 0;
  std::string error;
  if (output) {
    spout->SetSenderName(kCollageOutput);
    while (std::cin.read(reinterpret_cast<char*>(&width), 4) &&
           std::cin.read(reinterpret_cast<char*>(&height), 4)) {
      if (!validate_sender_dimensions(width, height, &count, &bytes, &error)) return 3;
      pixels.resize(bytes);
      if (!std::cin.read(reinterpret_cast<char*>(pixels.data()), bytes) ||
          !spout->SendImage(pixels.data(), width, height, GL_RGBA, false)) return 4;
      std::cout.put('K').flush();
    }
    spout->ReleaseSender();
  } else {
    std::string name;
    if (!std::getline(std::cin, name) || name.empty() ||
        lower_copy(name).find(lower_copy(kCollageOutput)) == 0) return 3;
    spout->SetReceiverName(name.c_str());
    // With two buffers the first pixel copy can still belong to the last
    // request, even after the caller waited for a different view to settle.
    spout->SetBuffers(2);
    char report_option[2] = {};
    const bool report_black = GetEnvironmentVariableA("CLIPFORVRCHAT_DOLLY_REPORT_BLACK",
        report_option, 2) == 1 && report_option[0] == '1';
    while (std::cin.get() == 'F') {
      spout_capture::CaptureFreshnessGate freshness;
      spout_capture::CollageDarkGate dark;
      const auto started = std::chrono::steady_clock::now();
      const auto deadline = started + std::chrono::seconds(3);
      for (;;) {
        if (std::chrono::steady_clock::now() >= deadline) return 5;
        HANDLE handle = nullptr;
        DWORD format = 0;
        // Dolly can register additional senders several frames after Play.
        // Wait for this exact name within the frame deadline, without
        // enumerating other applications or falling back to the active feed.
        if (!spout->GetSenderInfo(name.c_str(), width, height, handle, format)) {
          freshness = {};
          dark = {};
          std::this_thread::sleep_for(std::chrono::milliseconds(40));
          continue;
        }
        if (!validate_sender_dimensions(width, height, &count, &bytes, &error)) return 3;
        pixels.assign(bytes, 0);
        if (spout->ReceiveImage(pixels.data(), GL_RGBA, false, 0)) {
          if (spout->IsUpdated()) {
            freshness = {};
            dark = {};
            continue;
          }
          if (!receiver_matches(spout, name)) return 3;
          const long frame = spout->GetSenderFrame();
          const auto stats = analyze_rgba_frame(pixels, width, height);
          const bool is_new = spout->IsFrameNew();
          const bool blocked = report_black && dark.observe(stats, frame, is_new,
              std::chrono::duration_cast<std::chrono::milliseconds>(
                  std::chrono::steady_clock::now() - started).count());
          if (blocked || (!is_blank_frame(stats) && freshness.accept(frame, is_new))) {
            const int64_t received = std::chrono::duration_cast<std::chrono::milliseconds>(
                std::chrono::system_clock::now().time_since_epoch()).count();
            if (blocked) {
              const uint32_t empty = 0;
              std::cout.write(reinterpret_cast<const char*>(&empty), 4)
                       .write(reinterpret_cast<const char*>(&empty), 4)
                       .write(reinterpret_cast<const char*>(&received), 8).flush();
              break;
            }
            std::cout.write(reinterpret_cast<const char*>(&width), 4)
                     .write(reinterpret_cast<const char*>(&height), 4)
                     .write(reinterpret_cast<const char*>(&received), 8)
                     .write(reinterpret_cast<const char*>(pixels.data()), bytes).flush();
            break;
          }
        }
        std::this_thread::sleep_for(std::chrono::milliseconds(2));
      }
    }
    spout->ReleaseReceiver();
  }
  spout->CloseOpenGL();
  return 0;
}

} // namespace

int main(int argc, char **argv) {
  if (argc == 2 && (std::string(argv[1]) == "--collage-in" || std::string(argv[1]) == "--collage-out")) {
    SPOUTHANDLE spout = GetSpout();
    if (!spout) return 1;
    const int result = collage_pipe(spout, std::string(argv[1]) == "--collage-out");
    spout->Release();
    return result;
  }
  Options options;
  std::string parse_error;
  if (!parse_args(argc, argv, &options, &parse_error)) {
    print_error("invalid_arguments", parse_error);
    return 64;
  }
  SPOUTHANDLE spout = GetSpout();
  if (!spout) {
    print_error("spout_init_failed", "Spoutを初期化できませんでした。");
    return 1;
  }
  int rc = 0;
  if (options.list_senders) {
    rc = list_senders(spout, options.sender);
  } else if (options.diagnose) {
    rc = diagnose(spout, options);
  } else if (options.capture_session) {
    rc = capture_session(spout, options);
  } else {
    rc = capture(spout, options);
  }
  spout->Release();
  return rc;
}
