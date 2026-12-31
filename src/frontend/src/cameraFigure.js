// 構図の目安にする人型。頭を原点、正面を +Z とする。寸法は mm で記述し、描画時は m。
// 同じモデルをすべての構図で共有するため、形状と照明は最初の表示時に一度だけ計算する。
const turn = 2 * Math.PI
const subtract = (a, b) => [a[0] - b[0], a[1] - b[1], a[2] - b[2]]
const cross = ([x, y, z], [u, v, w]) => [y * w - z * v, z * u - x * w, x * v - y * u]
const unit = (v) => {
  const length = Math.hypot(...v) || 1
  return v.map(n => n / length)
}

export function makeCameraFigure() {
  const points = []
  const colors = []
  const indices = []

  // 周方向に閉じた輪を順に結ぶ。隣り合う点から法線を計算し、曲面の明暗をつける。
  function surface(rows, count, sample, lit = true) {
    const start = points.length
    const rings = Array.from({ length: rows }, (_, i) =>
      Array.from({ length: count }, (_, j) => sample(i, turn * j / count)))
    for (let i = 0; i < rows; i++) {
      for (let j = 0; j < count; j++) {
        const next = (j + 1) % count
        const [x, y, z, rgb] = rings[i][j]
        points.push([x / 1000, y / 1000, z / 1000])
        let light = 1
        let shine = 0
        if (lit) {
          const down = subtract(rings[Math.min(i + 1, rows - 1)][j], rings[Math.max(i - 1, 0)][j])
          const across = subtract(rings[i][next], rings[i][(j + count - 1) % count])
          const [nx, ny, nz] = unit(cross(down, across))
          const key = 0.49 * nx + 0.78 * ny + 0.38 * nz
          light = 0.85 + 0.26 * key + 0.08 * Math.max(0, ny)
          shine = 26 * Math.max(0, ny - 0.38 * nx - 0.29 * nz) ** 3
        }
        colors.push([(rgb >> 16) * light + shine, ((rgb >> 8) & 255) * light + shine, (rgb & 255) * light + shine * 1.25 + (1 - light) * 30])
        if (i) {
          const a = start + i * count + j
          const b = start + i * count + next
          indices.push(a - count, b - count, a, a, b - count, b)
        }
      }
    }
  }

  // 断面を上から順に指定する。各行は高さ、横と奥行きの半径、前後・左右のずれ、色。
  function loft(color, sections, count = 20) {
    surface(sections.length, count, (i, t) => {
      const [y, w, d, z = 0, x = 0, c = color] = sections[i]
      return [x + w * Math.sin(t), y, z + d * Math.cos(t), c]
    })
  }

  function oval(color, [x, y, z], [w, h, d], count = 12) {
    const rows = Math.ceil(count / 2) + 1
    surface(rows, count, (i, t) => {
      const angle = 0.001 + (Math.PI - 0.002) * i / (rows - 1)
      return [x + w * Math.sin(angle) * Math.sin(t), y + h * Math.cos(angle), z + d * Math.sin(angle) * Math.cos(t), color]
    })
  }

  function tube(color, radius, path, count = 8) {
    const start = points.length
    const frames = path.map((point, i) => {
      const tangent = unit(subtract(path[Math.min(i + 1, path.length - 1)], path[Math.max(i - 1, 0)]))
      const side = unit(cross(tangent, [0, 0, 1]))
      return [side, cross(tangent, side)]
    })
    surface(path.length, count, (i, t) => {
      const r = path[i][3] ?? radius
      const [side, front] = frames[i]
      const pos = side.map((v, axis) => path[i][axis] + r * (v * Math.sin(t) + front[axis] * Math.cos(t)))
      return [...pos, color]
    })
    // 袖口やフードを正面から見ても中が透けないように両端をふさぐ。
    const end = points.length - count
    for (let j = 1; j < count - 1; j++) indices.push(start, start + j + 1, start + j, end, end + j, end + j + 1)
  }

  const skin = 0xffd3b8
  const hair = 0x434274
  const midnight = 0x242743
  const blue = 0x415de0
  const white = 0xe9f1ff
  const mint = 0x54f3e6
  const sides = [-1, 1]

  // 顔の輪郭に沿って表情を配置する。横や後ろから見れば奥の目は輪郭に隠れる。
  const face = [
    [122, 1, 1, 0], [105, 67, 66, 0], [73, 100, 96, 2], [43, 114, 106, 4],
    [10, 118, 109, 4], [-25, 115, 108, 5], [-54, 105, 103, 6],
    [-78, 88, 87, 13], [-98, 63, 65, 23], [-114, 36, 41, 33], [-120, 1, 1, 39]
  ]
  loft(skin, face, 40)
  function facePoint(x, y, offset) {
    const i = face.findIndex(row => row[0] < y)
    const a = face[i - 1]
    const b = face[i]
    const mix = j => a[j] + (b[j] - a[j]) * (a[0] - y) / (a[0] - b[0])
    return [x, y, mix(3) + mix(2) * Math.sqrt(Math.max(0, 1 - (x / mix(1)) ** 2)) + offset]
  }
  function spot(color, x, y, w, h, offset, slope = 0, shadow = color) {
    surface(3, 20, (i, t) => {
      const r = i / 2
      const dx = -w * Math.sin(t) * r
      const dy = h * Math.cos(t) * r
      return [...facePoint(x + dx, y + dy + slope * dx, offset), dy < 0 ? shadow : color]
    }, false)
  }
  const arc = (count, sample) => Array.from({ length: count }, (_, i) => sample((i / (count - 1) - 0.5) * 2))
  for (const s of sides) {
    const x = s * 47
    spot(0xffaca1, s * 68, -41, 15, 4, 1.5)
    spot(0xfffbf6, x, -10, 25, 18, 2, s * 0.07)
    spot(0x29243e, x, -9, 16, 20, 3)
    spot(0x293357, x, -9, 13.4, 18, 4, 0, 0x47cddd)
    spot(0x191c3e, x, -7, 8.8, 12, 5)
    spot(0xffffff, x + 5, -2, 4.8, 5.4, 6)
    spot(0xe4fffc, x - 6, -19, 2, 2.5, 6)
    tube(0x2b2037, 3, arc(10, t => [...facePoint(x + s * t * 27, 8 - 14 * t * t + 4 * t, 6), 3.8 - 2 * Math.abs(t)]))
    tube(0x513954, 2, arc(9, t => [...facePoint(x + s * t * 20, 24 - 4 * t * t - t, 2.6), 2.7 - 1.5 * Math.abs(t)]))
  }
  oval(0xf8b49c, [0, -39, 110], [4.5, 5.5, 4])
  tube(0x9b4153, 2.1, arc(10, t => [...facePoint(t * 18, -68 + 6 * t * t, 2.8), 2.4 - 0.8 * Math.abs(t)]))

  // 頭頂から襟足までの面をつなぎ、髪の流れに沿って毛先の長さと光沢を変える。
  const hairRings = [
    [157, 1, 1, -4], [151, 46, 48, -3], [136, 79, 83, -4],
    [116, 103, 107, -4], [93, 121, 121, -3], [73, 130, 129, -2],
    [60, 135, 131, -2], [47, 138, 133, -4], [27, 140, 136, -7],
    [8, 141, 136, -10], [-34, 142, 136, -13], [-81, 142, 132, -17],
    [-116, 143, 127, -17], [-144, 145, 117, -15], [-155, 137, 107, -10],
    [-134, 122, 86, -13], [-116, 1, 1, -26]
  ]
  surface(hairRings.length, 96, (i, t) => {
    const [y, w, d, z] = hairRings[i]
    const a = t + 0.07 * Math.sin(i / 3) + i * 0.013
    const ripple = Math.cos(13 * a + Math.sin(4 * a))
    const ends = Math.max(0, (i - 10) / 4)
    const front = Math.min(1, Math.max(0, (Math.cos(t) - 0.52) * 8))
    const wave = ripple * w * (0.02 + ends * 0.021) - 24 * front * Math.min(1, Math.max(0, (71 - y) / 36))
    const level = y + front * Math.max(0, 35 - y) + ends * (6 * ripple + 6 * Math.sin(6 * a))
    const base = i >= 15 ? 0x292947 : i >= 13 ? 0x6b6fbe : i === 5 || i === 6 ? 0x54568a : hair
    return [(w + wave) * Math.sin(t), level, z + (d + wave) * Math.cos(t), base]
  })

  // 前髪の束は額の曲面に沿わせ、顔の中心と目元を残す。
  for (const [root, tip, bottom, span, color] of [
    [-81, -121, -64, 24, hair], [78, 122, -89, 26, hair],
    [-67, -109, 1, 21, 0x505081], [67, 102, 2, 24, 0x54538b],
    [-48, -87, 7, 27, 0x454579], [42, 79, 10, 33, 0x4d4d87],
    [-35, -50, 23, 29, 0x4f4e89], [16, 47, 19, 32, 0x56558e],
    [-15, 11, 2, 29, 0x4e5086]
  ]) {
    const side = Math.sign(tip)
    const strand = [[126, 0.32, 73], [99, 0.86, 102], [81, 1, 117], [68, 1, 125], [60, 0.97, 128],
      [46, 0.87, 131], [bottom * 0.45 + 22, 0.6, 132], [bottom * 0.75 + 10, 0.32, 129], [bottom, 0.01, 130]]
    loft(color, strand.map(([y, size, radius], i) => {
      const t = i / (strand.length - 1)
      const x = root + (tip - root) * t - 7 * side * Math.sin(t * Math.PI)
      const z = radius * Math.sqrt(1 - (x / 140) ** 2) - (bottom < 0 ? t * 14 : 0)
      const tint = i === 3 || (i === 4 && root > 0) ? color + 0x161624 : i === 8 ? 0x646bb2 : color
      return [y, size * span, size * 12, z, x, tint]
    }), 14)
  }

  for (const s of sides) {
    loft(0x534f88, [
      [105, 19, 16, 44, s * 76], [71, 27, 26, 63, s * 96],
      [29, 26, 29, 51, s * 108], [-26, 25, 31, 39, s * 116],
      [-78, 25, 33, 44, s * 110], [-120, 14, 20, 54, s * 100, 0x6567ae],
      [-142, 1, 1, 73, s * 85, 0x7d83cf]
    ], 14)
  }

  // ヘッドホンと髪留め。横顔、俯瞰、左右の見分けにも使う。
  const band = arc(29, t => [143 * Math.sin(t * 1.49), 163 * Math.cos(t * 1.49), -15])
  tube(midnight, 13, band, 12)
  tube(0xaacaff, 4, band.map(([x, y, z]) => [x * 1.08, y * 1.078, z]))
  for (const s of sides) {
    oval(midnight, [s * 138, -9, -10], [33, 66, 57], 20)
    oval(white, [s * 157, -9, -10], [22, 55, 48], 20)
    oval(midnight, [s * 169, -9, -10], [16, 47, 40], 20)
    oval(mint, [s * 181, -9, -10], [7, 28, 25], 18)
    oval(0x333e75, [s * 184, -9, -10], [7, 20, 17], 16)
  }
  tube(0xffca62, 4, [[-116, 46, 91], [-92, 51, 119], [-72, 54, 129]])
  tube(0xffca62, 4, [[-112, 62, 95], [-91, 67, 118], [-75, 69, 126]])

  // ゆったりしたパーカー。フード・身頃・裾、色を切り替えた袖を別々に成形する。
  loft(skin, [[-74, 48, 49, 0, 0, 0xc67e69], [-123, 45, 47, 0, 0, 0xd88f71], [-160, 44, 45], [-188, 53, 54], [-213, 85, 68]])
  loft(midnight, [[-151, 51, 52], [-161, 77, 66], [-203, 96, 81], [-221, 84, 68]])
  loft(blue, [
    [-176, 26, 40], [-205, 107, 83], [-235, 177, 99], [-292, 193, 113],
    [-348, 167, 125, 11], [-452, 153, 111, 6], [-580, 173, 123, 0, 8],
    [-672, 190, 132, 2, 14], [-696, 176, 123, 2, 14], [-705, 1, 1, 2, 14]
  ])
  loft(0x364694, [[-680, 176, 124, 2, 14], [-718, 172, 120, 2, 14], [-722, 1, 1, 2, 14]])
  loft(0x3446b5, [
    [-137, 47, 35, -79], [-159, 120, 76, -101], [-195, 148, 84, -99],
    [-225, 151, 83, -105], [-249, 147, 69, -104], [-274, 144, 76, -112],
    [-303, 121, 75, -114], [-338, 77, 47, -109], [-371, 1, 1, -101]
  ])
  tube(0x536dd9, 4, [[0, -159, -176], [0, -196, -183], [0, -225, -188], [0, -249, -172], [0, -274, -188], [0, -303, -189], [0, -335, -157], [0, -366, -109]])
  for (const s of sides) {
    tube(0x5c79f4, 26, [
      [s * 113, -169, -98, 39], [s * 105, -170, -50, 47], [s * 91, -171, 21, 41],
      [s * 78, -189, 68, 39], [s * 47, -213, 85, 32], [s * 4, -234, 103, 19]
    ], 12)
    oval(midnight, [s * 48, -212, 113], [11, 11, 9])
    tube(white, 5, [[s * 48, -212, 122], [s * 44, -269, 119], [s * 46, -343, 139], [s * 53, -395 + 18 * s, 135]])
    oval(mint, [s * 53, -398 + 18 * s, 135], [7, 17, 7])
    loft(blue, [
      [-218, 18, 25, 0, s * 136], [-239, 63, 78, 0, s * 156],
      [-280, 75, 90, -3, s * 182], [-355, 75, 84, -12, s * 211],
      [-385, 73, 80, -14, s * 221, mint], [-400, 73, 80, -15, s * 226, mint],
      [-402, 73, 80, -15, s * 226, white], [-467, 76, 78, -17, s * 243, white],
      [-506, 64, 71, -8, s * 245, white], [-545, 43, 50, 8, s * 247, white]
    ], 16)
    if (s === 1) {
      // 右手をポケットに入れた姿勢
      tube(white, 63, [[238, -435, -17, 48], [244, -481, -9, 73], [242, -526, 18, 82], [224, -554, 64, 70],
        [191, -574, 92, 71], [148, -593, 114, 64], [138, -596, 121, 43]], 16)
      tube(midnight, 44, [[149, -595, 112], [119, -602, 123], [89, -609, 128, 37]], 12)
    } else {
      loft(white, [[-483, 59, 66, -12, -242], [-540, 76, 78, 11, -252], [-671, 67, 68, 53, -262], [-704, 50, 58, 61, -260]], 16)
      loft(midnight, [[-698, 49, 55, 61, -260], [-739, 44, 48, 74, -259]])
      loft(skin, [[-727, 32, 40, 78, -259], [-775, 33, 48, 82, -257],
        [-812, 28, 43, 86, -251], [-862, 11, 29, 81, -244], [-869, 1, 1, 81, -239]], 12)
      oval(skin, [-241, -793, 129], [14, 33, 16])
    }

    // 片脚を半歩前に。靴底の高さは床の高さにそろえる。
    const footX = s * 132 + 9
    const footZ = -s * 51
    loft(midnight, [
      [-643, 73, 85, 0, s * 71 + 13], [-747, 94, 112, -7, s * 85 + 14],
      [-867, 82, 98, 0, s * 92 + 9], [-1004, 73, 77, 14 + footZ, footX - s * 19],
      [-1055, 69, 71, footZ, footX - s * 14], [-1130, 69, 74, -14 + footZ, footX - s * 9],
      [-1318, 45, 50, footZ, footX], [-1388, 47, 54, footZ, footX]
    ], 14)
    loft(white, [
      [-1330, 46, 51, footZ, footX], [-1344, 58, 68, footZ, footX],
      [-1385, 59, 73, footZ, footX], [-1420, 65, 120, footZ + 48, footX + 7 * s],
      [-1444, 67, 132, footZ + 59, footX + 10 * s, blue],
      [-1452, 67, 132, footZ + 59, footX + 10 * s, blue],
      [-1456, 69, 134, footZ + 59, footX + 10 * s], [-1480, 67, 131, footZ + 59, footX + 10 * s],
      [-1480, 1, 1, footZ + 59, footX]
    ], 18)
  }
  loft(0x354dc9, [
    [-514, 58, 16, 109, 10], [-539, 79, 29, 102, 10],
    [-622, 140, 52, 94, 10], [-657, 138, 44, 95, 10], [-668, 1, 1, 99, 10]
  ], 18)
  return { points, colors, indices: new Uint16Array(indices) }
}
