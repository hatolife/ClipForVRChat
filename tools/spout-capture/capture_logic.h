#pragma once

#include <algorithm>
#include <cctype>
#include <cmath>
#include <cstdint>
#include <cstddef>
#include <iomanip>
#include <sstream>
#include <string>
#include <vector>

namespace spout_capture {

inline bool sender_matches_requested(const std::string &candidate, const std::string &requested) {
  return candidate.size() == requested.size() &&
         std::equal(candidate.begin(), candidate.end(), requested.begin(),
                    [](unsigned char a, unsigned char b) { return std::tolower(a) == std::tolower(b); });
}

inline constexpr const char *vrchat_senders[] = {"VRCSender1", "VRCSender2", "VRCSender3", "VRCSender4"};

inline bool is_vrchat_sender(const std::string &candidate) {
  for (const auto *name : vrchat_senders) {
    if (sender_matches_requested(candidate, name)) return true;
  }
  return false;
}

// Spout の一覧にない場合も共有テクスチャの存在を確認できた名前だけを補う。
template <typename Probe>
void include_live_sender(std::vector<std::string> &names, const std::string &name, Probe available) {
  const bool listed = std::any_of(names.begin(), names.end(), [&](const std::string &entry) {
    return sender_matches_requested(entry, name);
  });
  if (!listed && available(name)) names.push_back(name);
}

template <typename Probe>
void include_vrchat_senders(std::vector<std::string> &names, Probe available) {
  for (const auto *name : vrchat_senders) include_live_sender(names, name, available);
}

// Only probe a specifically requested name. Do not auto-select the
// application's own output, including when Spout has added a suffix.
inline bool direct_sender_candidate(const std::string &requested, const std::string &output) {
  return !requested.empty() && requested.size() < 256 &&
         !sender_matches_requested(requested.substr(0, output.size()), output);
}

// 手動選択した名前の確認は自動選択の候補に影響させない。
template <typename Probe>
void include_requested_sender(std::vector<std::string> &names, const std::string &requested,
                              const std::string &output, Probe available) {
  if (direct_sender_candidate(requested, output)) include_live_sender(names, requested, available);
}

// 2バッファ受信の最初の有効コピーは前回画像なので、構図ごとに捨てる。
// 番号なしsenderはSDKが毎回コピーするため、次の有効コピーで排出する。
// 呼び出し側は受信先をゼロ初期化し、未コピーではacceptを呼ばない。
struct CaptureFreshnessGate {
	int64_t boundary = -1;
	bool unnumbered_copy = false;
	bool accept(int64_t frame, bool is_new) {
		if (frame <= 0) {
			boundary = -1;
			const bool drained = unnumbered_copy;
			unnumbered_copy = true;
			return drained;
		}
		unnumbered_copy = false;
		if (!is_new) return false;
		if (boundary < 0) { boundary = frame; return false; }
		return frame != boundary;
	}
};

// Match the Go streamViewComparison on the unencoded session frames.
// Return a hint only. A matching picture alone does not prove a failed move.
inline bool same_view(const std::vector<unsigned char> &first, const std::vector<unsigned char> &next,
                      unsigned int width, unsigned int height, bool *stable_layout = nullptr) {
  if (stable_layout) *stable_layout = false;
  constexpr size_t cols = 64, rows = 36, samples = cols * rows;
  // A blinking face or moving foliage can trip the strict frame test. Also
  // compare local mean colours in 16 x 9 cells, preserving their position.
  constexpr size_t block = 4, cells = samples / (block * block);
  struct Cell {
    int reference = 0;
    int delta[3] = {};
  };
  Cell grid[cells] = {};
  if (width < cols || height < rows || next.size() != first.size() ||
      first.size() / 4 / height != width || first.size() % (4ULL * height) != 0) return false;
  size_t diff = 0, changed = 0;
  for (size_t row = 0; row < rows; ++row) {
    const size_t y = (2 * row + 1) * height / (2 * rows);
    for (size_t col = 0; col < cols; ++col) {
      const size_t x = (2 * col + 1) * width / (2 * cols);
      const size_t offset = 4 * (y * width + x);
      int d = 0;
      const size_t cell = (row / block) * (cols / block) + col / block;
      for (size_t c = 0; c < 3; ++c) {
        const int change = first[offset + c] - next[offset + c];
        grid[cell].reference += first[offset + c];
        grid[cell].delta[c] += change;
        d += std::abs(change);
      }
      diff += d;
      if (d > 3 * 12) ++changed;
    }
  }
  if (stable_layout && changed * 100 <= samples * 45) {
    // Compare the layout of light and shade relative to the contrast of
    // both images. Guard against uniform frames and colour or exposure
    // changes that preserve the same pattern.
    constexpr double divisor = block * block * 3;
    double sum_a = 0, sum_b = 0, energy_a = 0, energy_b = 0;
    double error = 0, color_error = 0;
    for (const auto &cell : grid) {
      const auto &d = cell.delta;
      const double a = cell.reference / divisor;
      const double b = a - (d[0] + d[1] + d[2]) / divisor;
      sum_a += a;
      sum_b += b;
      energy_a += a * a;
      energy_b += b * b;
      error += (a - b) * (a - b);
      color_error += (std::abs(d[0]) + std::abs(d[1]) + std::abs(d[2])) / divisor;
    }
    energy_a -= sum_a * sum_a / cells;
    energy_b -= sum_b * sum_b / cells;
    *stable_layout = (std::min)(energy_a, energy_b) >= 36 * cells &&
                     std::abs(sum_a - sum_b) <= 6 * cells && color_error <= 15 * cells &&
                     4 * error <= energy_a + energy_b;
  }
  return diff <= samples * 3 * 2 && changed * 100 <= samples * 3;
}

struct FrameStats {
  int samples = 0;
  double mean = 0.0;
  double stddev = 0.0;
  double near_white_ratio = 0.0;
  double near_black_ratio = 0.0;
  double transparent_ratio = 0.0;
};

struct CaptureObservation {
  bool saw_receive_success = false;
  bool saw_frame_advance = false;
  bool saw_non_blank_frame = false;
  int receive_attempts = 0;
  int receive_successes = 0;
  int64_t first_sender_frame = -1;
  int64_t last_sender_frame = -1;
  int64_t last_received_frame = -1;
  FrameStats last_stats;
};

enum class CaptureFrameState {
  NoNewFrame,
  ReceiveStalled,
  BlankFrame,
  ValidFrame,
};

inline FrameStats analyze_rgba_frame(const std::vector<unsigned char> &rgba, unsigned int width, unsigned int height) {
  FrameStats stats;
  if (width == 0 || height == 0 || rgba.empty()) {
    return stats;
  }
  unsigned int step_x = 1;
  unsigned int step_y = 1;
  const unsigned int max_samples = 16384;
  while ((width / step_x) * (height / step_y) > max_samples) {
    if (width / step_x >= height / step_y) {
      step_x++;
    } else {
      step_y++;
    }
  }
  double sum = 0.0;
  double sum_sq = 0.0;
  double near_white = 0.0;
  double near_black = 0.0;
  double transparent = 0.0;
  for (unsigned int y = 0; y < height; y += step_y) {
    for (unsigned int x = 0; x < width; x += step_x) {
      const size_t i = (static_cast<size_t>(y) * width + x) * 4;
      if (i + 3 >= rgba.size()) {
        continue;
      }
      const double r = static_cast<double>(rgba[i]);
      const double g = static_cast<double>(rgba[i + 1]);
      const double b = static_cast<double>(rgba[i + 2]);
      const double a = static_cast<double>(rgba[i + 3]);
      const double luma = 0.2126 * r + 0.7152 * g + 0.0722 * b;
      sum += luma;
      sum_sq += luma * luma;
      if (luma >= 250.0 && a >= 250.0) {
        near_white++;
      }
      if (luma <= 5.0 && a >= 250.0) {
        near_black++;
      }
      if (a <= 5.0) {
        transparent++;
      }
      stats.samples++;
    }
  }
  if (stats.samples == 0) {
    return stats;
  }
  const double samples = static_cast<double>(stats.samples);
  stats.mean = sum / samples;
  const double variance = (std::max)(0.0, (sum_sq / samples) - (stats.mean * stats.mean));
  stats.stddev = std::sqrt(variance);
  stats.near_white_ratio = near_white / samples;
  stats.near_black_ratio = near_black / samples;
  stats.transparent_ratio = transparent / samples;
  return stats;
}

inline bool is_blank_frame(const FrameStats &stats) {
  if (stats.samples == 0) {
    return true;
  }
  if (stats.transparent_ratio > 0.99) {
    return true;
  }
  if (stats.near_black_ratio > 0.99 && stats.stddev < 1.5) {
    return true;
  }
  if (stats.near_white_ratio > 0.99 && stats.stddev < 1.5) {
    return true;
  }
  return false;
}

// A parked camera can be below the floor. Warmup needs evidence of a real
// pixel transfer, not a publishable image. Never accept a cleared buffer
// (ReceiveImage can say connected without writing any pixels).
inline bool is_dark_warmup(const FrameStats &stats) {
  return stats.samples > 0 && stats.transparent_ratio < 0.01 &&
         stats.mean < 4.0 && stats.near_black_ratio >= 0.95;
}

// A black Dolly source can be behind a wall. Only report it when fresh
// opaque copies keep arriving. A stalled sender must remain a timeout.
struct CollageDarkGate {
  CaptureFreshnessGate freshness;
  int64_t first_ms = -1;
  bool observe(const FrameStats &stats, int64_t frame, bool is_new, int64_t now_ms) {
    if (!is_blank_frame(stats) || !is_dark_warmup(stats)) {
      *this = {};
      return false;
    }
    if (!freshness.accept(frame, is_new)) return false;
    freshness.boundary = frame;
    if (first_ms < 0) first_ms = now_ms;
    return now_ms - first_ms >= 350;
  }
};

inline CaptureFrameState classify_capture_frame_state(const CaptureObservation &observation) {
  if (observation.saw_non_blank_frame) {
    return CaptureFrameState::ValidFrame;
  }
  if (observation.saw_receive_success) {
    return CaptureFrameState::BlankFrame;
  }
  if (observation.saw_frame_advance) {
    return CaptureFrameState::ReceiveStalled;
  }
  return CaptureFrameState::NoNewFrame;
}

inline const char *capture_frame_state_code(CaptureFrameState state) {
  switch (state) {
  case CaptureFrameState::NoNewFrame:
    return "capture_no_new_frame";
  case CaptureFrameState::ReceiveStalled:
    return "capture_receive_stalled";
  case CaptureFrameState::BlankFrame:
    return "capture_blank_frame";
  case CaptureFrameState::ValidFrame:
    return "capture_success";
  }
  return "capture_unknown";
}

inline const char *capture_frame_state_message(CaptureFrameState state) {
  switch (state) {
  case CaptureFrameState::NoNewFrame:
    return "Spout senderは見つかりましたが、timeout内に新しいフレームを受信できませんでした。VRChat Stream Cameraが更新されているか確認してください。";
  case CaptureFrameState::ReceiveStalled:
    return "Spout senderのフレーム番号は進みましたが、画像を受信できませんでした。VRChat Stream CameraとSpout受信状態を確認してください。";
  case CaptureFrameState::BlankFrame:
    return "Spoutフレームは取得できましたが、timeout内に有効な映像になりませんでした。VRChat Stream Cameraの映像が表示されているか確認してください。";
  case CaptureFrameState::ValidFrame:
    return "Spoutフレームを取得できました。";
  }
  return "Spout取得状態を判定できませんでした。";
}

inline std::string format_frame_stats(const FrameStats &stats) {
  std::ostringstream out;
  out << "samples=" << stats.samples
      << " mean=" << std::fixed << std::setprecision(2) << stats.mean
      << " stddev=" << std::fixed << std::setprecision(2) << stats.stddev
      << " near_white=" << std::fixed << std::setprecision(4) << stats.near_white_ratio
      << " near_black=" << std::fixed << std::setprecision(4) << stats.near_black_ratio
      << " transparent=" << std::fixed << std::setprecision(4) << stats.transparent_ratio;
  return out.str();
}

} // namespace spout_capture
