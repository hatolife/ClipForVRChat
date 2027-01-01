#include "capture_logic.h"

#include <cstdlib>
#include <iostream>
#include <vector>

using spout_capture::CaptureFrameState;
using spout_capture::CaptureObservation;

namespace {

void expect(bool condition, const char *message) {
  if (!condition) {
    std::cerr << message << "\n";
    std::exit(1);
  }
}

void test_missing_vrchat_senders() {
  expect(spout_capture::is_vrchat_sender("vrcSENDER1"), "recognize numbered VRChat senders");
  expect(!spout_capture::is_vrchat_sender("VRCSender20"), "reject unknown slot");
  expect(!spout_capture::is_vrchat_sender("VRCSender1 preview"), "reject look-alike sender");
  std::vector<std::string> names;
  spout_capture::include_vrchat_senders(names, [](const std::string &name) {
    return name == "VRCSender1";
  });
  expect(names == std::vector<std::string>{"VRCSender1"}, "recover a live sender from an empty list");
  names = {"other", "vrcsender1", "VRCSender20"};
  std::vector<std::string> requests;
  spout_capture::include_vrchat_senders(names, [&](const std::string &name) {
    requests.push_back(name);
    return name == "VRCSender2" || name == "VRCSender4";
  });
  expect(requests == std::vector<std::string>{"VRCSender2", "VRCSender3", "VRCSender4"},
         "only probe missing numbered senders, ignoring case");
  expect(names == std::vector<std::string>{"other", "vrcsender1", "VRCSender20", "VRCSender2", "VRCSender4"},
         "retain other entries without inventing missing slots");
  expect(!spout_capture::sender_matches_requested("VRCSender2", "VRCSender1"), "reject a different sender");
  expect(!spout_capture::sender_matches_requested("VRCSender1 (2)", "VRCSender1"), "reject a suffix");
  const std::string output = "ClipForVRChat Collage";
  expect(spout_capture::direct_sender_candidate("named camera", output), "allow an explicit sender");
  expect(!spout_capture::direct_sender_candidate("", output), "do not extend automatic discovery");
  expect(!spout_capture::direct_sender_candidate("clipforvrchat COLLAGE (2)", output), "exclude loopback");
  expect(!spout_capture::direct_sender_candidate(std::string(256, 'x'), output), "no truncated matches");

  names.clear();
  requests.clear();
  const auto probe = [&](const std::string &name) {
    requests.push_back(name);
    return name == "named camera";
  };
  spout_capture::include_requested_sender(names, "", output, probe);
  spout_capture::include_requested_sender(names, "clipforvrchat COLLAGE (2)", output, probe);
  spout_capture::include_requested_sender(names, "offline", output, probe);
  expect(names.empty(), "offline names do not suppress recovery");
  spout_capture::include_requested_sender(names, "named camera", output, probe);
  spout_capture::include_requested_sender(names, "Named Camera", output, probe);
  expect(names == std::vector<std::string>{"named camera"}, "include the requested live sender once");
  expect(requests == std::vector<std::string>{"offline", "named camera"}, "probe only missing external names");
}

void test_session_view_difference() {
  constexpr unsigned w = 128, h = 72;
  std::vector<unsigned char> first(w * h * 4, 255);
  for (unsigned y = 0; y < h; ++y) {
    for (unsigned x = 0; x < w; ++x) {
      const auto offset = (y * w + x) * 4;
      first[offset] = first[offset + 1] = first[offset + 2] = x;
    }
  }
  auto next = first;
  for (auto &v : next) if (v < 255) ++v;
  expect(spout_capture::same_view(first, next, w, h), "tolerate renderer noise");
  for (unsigned y = 0; y < h; ++y) {
    for (unsigned x = 0; x < w; ++x) {
      const auto offset = (y * w + x) * 4;
      next[offset] = next[offset + 1] = next[offset + 2] = w - 1 - x;
    }
  }
  expect(!spout_capture::same_view(first, next, w, h), "equal histograms do not imply a stationary camera");
  next = first;
  std::fill_n(next.begin(), next.size() / 16, 80);
  expect(!spout_capture::same_view(first, next, w, h), "localized changes matter");
  // A small animated area keeps the framing even when strict matching fails.
  bool stable = false;
  next = first;
  for (unsigned y = 20; y < 44; ++y) {
    for (unsigned x = 48; x < 80; ++x) {
      const auto offset = (y * w + x) * 4;
      next[offset] += 45;
      next[offset + 1] += 45;
      next[offset + 2] += 45;
    }
  }
  expect(!spout_capture::same_view(first, next, w, h, &stable) && stable, "movement within a stable layout");
  for (unsigned y = 0; y < h; ++y) {
    for (unsigned x = 0; x < w; ++x) {
      const auto offset = (y * w + x) * 4;
      next[offset] = next[offset + 1] = next[offset + 2] = w - 1 - x;
    }
  }
  expect(!spout_capture::same_view(first, next, w, h, &stable) && !stable, "different framing with same histogram");
  next = first;
  for (auto &v : next) if (v < 200) v += 9;
  expect(!spout_capture::same_view(first, next, w, h, &stable) && !stable, "widespread tonal shift");
  next.pop_back();
  stable = true;
  expect(!spout_capture::same_view(first, next, w, h, &stable) && !stable, "no layout on incomplete frame");
  expect(!spout_capture::same_view(first, next, w, h), "incomplete frame");
  expect(!spout_capture::same_view(first, first, 0, h), "empty width");
  expect(!spout_capture::same_view(first, first, 32, w * h / 32), "too few columns");
}

void test_analyze_rgba_frame_tracks_transparency() {
  std::vector<unsigned char> rgba = {
      0, 0, 0, 0,
      0, 0, 0, 0,
      0, 0, 0, 0,
      0, 0, 0, 0,
  };
  auto stats = spout_capture::analyze_rgba_frame(rgba, 1, 1);
  expect(stats.samples == 1, "transparent frame should produce one sample");
  expect(stats.transparent_ratio == 1.0, "transparent frame should report transparency");
  expect(spout_capture::is_blank_frame(stats), "transparent frame should be blank");
  expect(!spout_capture::is_dark_warmup(stats), "cleared buffers cannot warm up a receiver");
  rgba[3] = 255;
  stats = spout_capture::analyze_rgba_frame(rgba, 1, 1);
  expect(spout_capture::is_dark_warmup(stats), "parked opaque black pixels can warm up a receiver");
  expect(spout_capture::is_blank_frame(stats), "opaque black remains unsuitable for capture");
  stats.samples = 16384;
  stats.mean = 0.322218;
  stats.stddev = 1.33734;
  stats.near_black_ratio = 0.997925;
  expect(spout_capture::is_dark_warmup(stats) && spout_capture::is_blank_frame(stats),
         "observed below-floor scene should prepare the session without turning into a shot");
  spout_capture::CollageDarkGate gate;
  expect(!gate.observe(stats, 20, true, 0) && !gate.observe(stats, 21, true, 500) &&
         !gate.observe(stats, 22, true, 760) && !gate.observe(stats, 22, true, 850) &&
         !gate.observe(stats, 23, false, 860),
         "one new black frame or stale copies must not trigger a Dolly reshoot");
  expect(gate.observe(stats, 23, true, 870), "repeated fresh opaque black frames can request a reshoot");
  auto cleared = stats;
  cleared.transparent_ratio = 1.0;
  expect(!gate.observe(cleared, 24, true, 900) && !gate.observe(stats, 25, true, 950),
         "a cleared texture resets black frame confirmation");
  auto dim = stats;
  dim.stddev = 4;
  expect(!gate.observe(dim, 26, true, 1000), "nonblank images still use the usual RGBA path");
  stats.samples = 0;
  expect(!spout_capture::is_dark_warmup(stats), "ignore absent statistics");
  stats = spout_capture::analyze_rgba_frame(std::vector<unsigned char>(4, 255), 1, 1);
  expect(!spout_capture::is_dark_warmup(stats), "do not relax white frame checks");
  expect(!gate.observe(stats, 27, true, 1100), "do not report white frames as occlusion");
}

void test_classify_capture_frame_state() {
  CaptureObservation no_new_frame;
  expect(spout_capture::classify_capture_frame_state(no_new_frame) == CaptureFrameState::NoNewFrame,
         "empty observation should classify as no new frame");

  CaptureObservation stalled;
  stalled.saw_frame_advance = true;
  expect(spout_capture::classify_capture_frame_state(stalled) == CaptureFrameState::ReceiveStalled,
         "frame advance without receive should classify as receive stalled");

  CaptureObservation blank;
  blank.saw_receive_success = true;
  expect(spout_capture::classify_capture_frame_state(blank) == CaptureFrameState::BlankFrame,
         "blank receive without progress should classify as blank frame");

  CaptureObservation valid;
  valid.saw_receive_success = true;
  valid.saw_frame_advance = true;
  valid.saw_non_blank_frame = true;
  expect(spout_capture::classify_capture_frame_state(valid) == CaptureFrameState::ValidFrame,
         "non blank receive should classify as valid frame");
}

} // namespace

int main() {
  test_session_view_difference();
  test_missing_vrchat_senders();
	spout_capture::CaptureFreshnessGate transition;
	expect(!transition.accept(0, false), "first unnumbered copy must be discarded");
	expect(!transition.accept(10, true), "numbered transition must establish its own boundary");
	expect(!transition.accept(10, false), "unchanged numbered receive must not be accepted");
	expect(transition.accept(11, true), "numbered advance should complete readback");
	expect(!transition.accept(0, false), "return to unnumbered must flush again");
	expect(transition.accept(0, false), "disabled counter must not require IsFrameNew");
	spout_capture::CaptureFreshnessGate no_copy;
	std::vector<unsigned char> empty_pixels(16, 0);
	if (!spout_capture::is_blank_frame(spout_capture::analyze_rgba_frame(empty_pixels, 2, 2))) {
		no_copy.accept(0, false);
	}
	expect(!no_copy.accept(0, false), "empty receive must not count as first copied buffer");

	// 番号未提供・フレームカウント無効の両方で5構図がずれないことを確認する。
	for (bool new_flag : {false, true}) {
		int buffered = 0;
		std::vector<int> photos;
		for (int pose = 1; pose <= 5; ++pose) {
			spout_capture::CaptureFreshnessGate gate;
			for (int copy = 0; copy < 2; ++copy) {
				const int pixels = buffered;
				buffered = pose;
				if (gate.accept(0, new_flag)) photos.push_back(pixels);
			}
		}
		expect(photos == std::vector<int>({1, 2, 3, 4, 5}), "unnumbered SDK copies must preserve all five poses");
	}

  int buffered_pose = 0;
  int sender_frame = 1;
  std::vector<int> photos;
  for (int pose = 1; pose <= 5; ++pose) {
    spout_capture::CaptureFreshnessGate gate;
    for (int attempt = 0; attempt < 4; ++attempt) {
      const int received_pose = buffered_pose;
      buffered_pose = pose; // Model the SDK's two-buffer readback.
      if (gate.accept(sender_frame++, true)) {
        photos.push_back(received_pose);
        break;
      }
    }
  }
  expect(photos == std::vector<int>({1, 2, 3, 4, 5}), "buffered readback must preserve all five pose identities");
  for (int pose = 1; pose <= 5; ++pose) {
    spout_capture::CaptureFreshnessGate gate;
    expect(!gate.accept(0, true), "first unnumbered copy must discard stale pixels");
    expect(!gate.accept(pose * 100, false), "no receive update must not establish boundary");
    expect(!gate.accept(pose * 100, true), "first update contains previous pose pixels");
    expect(!gate.accept(pose * 100, true), "same numbered frame must not drain twice");
    expect(gate.accept(pose * 100 + 1, true), "next update contains current pose, including final pose");
  }
  test_analyze_rgba_frame_tracks_transparency();
  test_classify_capture_frame_state();
  return 0;
}
