// 纯 SVG 商品插画。所有实例用独立渐变 ID，同一商品可以同时出现在列表和购物车中。
import { useId } from "react";
export function Art({ sku }: { sku: string }) {
  const id = useId().replaceAll(":", "");
  const fill = (index: number) => "url(#" + id + index + ")";
  return (
    <svg viewBox="0 0 260 190" aria-hidden="true" className="art">
      <defs>
        {[
          ["#ffde73", "#f6a626", "#d77616"],
          ["#aec6e8", "#6987b3", "#334a73"],
          ["#48a896", "#1b7166", "#0b4138"],
          ["#fffef5", "#f0e3c8", "#c6ac8e"],
          ["#b9e3d4", "#79bfac", "#3f8977"],
          ["#ff996e", "#eb6540", "#b94323"],
        ].map(([a, b, c], i) => (
          <linearGradient key={i} id={id + i} x2="0.95" y2=".35">
            <stop stopColor={a} />
            <stop offset=".7" stopColor={b} />
            <stop offset="1" stopColor={c} />
          </linearGradient>
        ))}
        <filter id={id + "blur"} x="-40%" width="180%" y="-150%" height="400%">
          <feGaussianBlur stdDeviation="5" />
        </filter>
      </defs>
      <ellipse
        cx="134"
        cy="160"
        rx="70"
        ry="8"
        fill="#30211c"
        opacity=".15"
        filter={"url(#" + id + "blur)"}
      />
      {sku === "GO-MUG" ? (
        <g transform="translate(-8 0)">
          <path
            d="M175 72C242 41 233 135 176 128"
            fill="none"
            stroke="#d88420"
            strokeWidth="18"
          />
          <path
            d="M175 69C242 38 233 132 176 125"
            fill="none"
            stroke={fill(0)}
            strokeWidth="14"
          />
          <path
            d="M69 55L74 136C76 167 178 168 182 136L187 55"
            fill={fill(0)}
          />
          <ellipse cx="128" cy="55" rx="59" ry="17" fill="#ffe598" />
          <ellipse cx="128" cy="55" rx="53" ry="13" fill="#bc631c" />
          <ellipse cx="128" cy="59" rx="49" ry="9" fill="#633a29" />
          <path
            d="M81 78l3 45"
            stroke="#fffabc"
            opacity=".62"
            strokeLinecap="round"
            strokeWidth="5"
          />
          <g fill="#4f3623">
            <ellipse cx="111" cy="99" rx="3" ry="6" />
            <ellipse cx="138" cy="99" rx="3" ry="6" />
          </g>
          <path
            d="M102 114Q124 142 148 114"
            fill="none"
            stroke="#4f3623"
            strokeWidth="5"
            strokeLinecap="round"
          />
        </g>
      ) : sku === "AUDIO" ? (
        <g transform="rotate(-15 130 96)" strokeLinecap="round">
          <path
            d="M67 105C52 3 211 -1 193 106"
            fill="none"
            stroke="#2d4567"
            strokeWidth="18"
          />
          <path
            d="M66 98C56 -1 209 -2 194 97"
            fill="none"
            stroke={fill(1)}
            strokeWidth="15"
          />
          <path
            d="M76 58Q98 10 153 31"
            fill="none"
            stroke="#d9ebfc"
            strokeWidth="3"
          />
          {[0, 1].map((i) => (
            <g key={i} transform={i ? "translate(260 0) scale(-1 1)" : ""}>
              <g transform="rotate(-10 82 120)">
                <rect
                  x="52"
                  y="87"
                  width="41"
                  height="68"
                  rx="20"
                  fill={fill(1)}
                />
                <rect
                  x="74"
                  y="79"
                  width="33"
                  height="83"
                  rx="16"
                  fill="#334a6b"
                />
                <rect
                  x="78"
                  y="79"
                  width="32"
                  height="83"
                  rx="16"
                  fill={fill(1)}
                />
                <path
                  d="M89 88q-5 3 -5 15"
                  stroke="#daeaff"
                  strokeWidth="3"
                  fill="none"
                />
              </g>
            </g>
          ))}
        </g>
      ) : sku === "GO-BOOK" || sku === "NOTE" ? (
        <g transform="translate(69 37) rotate(-12 60 56) skewX(7)">
          <rect
            x="-5"
            y="4"
            width="111"
            height="127"
            rx="6"
            fill={sku === "NOTE" ? "#a43720" : "#11483f"}
          />
          <rect x="0" y="5" width="105" height="122" rx="3" fill={fill(3)} />
          <rect
            x="-5"
            y="-7"
            width="111"
            height="126"
            rx="5"
            fill={fill(sku === "NOTE" ? 5 : 2)}
          />
          <path d="M5 -5V118" stroke="#fff" opacity=".35" strokeWidth="2" />
          {sku === "NOTE" ? (
            <>
              <rect
                x="21"
                y="13"
                width="52"
                height="31"
                rx="2"
                fill="#fff5d9"
              />
              <text
                x="26"
                y="32"
                fontFamily="Georgia"
                fontStyle="italic"
                fontSize="12"
                fill="#893c2f"
              >
                Notes
              </text>
              <path d="M87 -6V120" stroke="#733326" strokeWidth="6" />
            </>
          ) : (
            <g fill="#fffde7">
              <text x="13" y="40" fontSize="47" fontWeight="900">
                Go
              </text>
              <text x="16" y="58" fontSize="11" letterSpacing="2">
                实战手册
              </text>
              {Array.from({ length: 6 }, (_, i) => (
                <path
                  key={i}
                  d={`M14 ${80 + i * 5} Q32 ${65 + i * 5} 52 ${80 + i * 5} T99 ${80 + i * 5}`}
                  fill="none"
                  stroke="#b6f097"
                  strokeWidth="2"
                />
              ))}
            </g>
          )}
        </g>
      ) : sku === "CLOCK" ? (
        <g transform="rotate(8 130 96)">
          <path
            d="M100 131L83 162M160 131L177 162M98 54L86 36M162 54L174 36M130 46V25"
            stroke="#7d6748"
            strokeWidth="8"
            strokeLinecap="round"
          />
          <circle cx="135" cy="97" r="61" fill={fill(4)} />
          <circle cx="125" cy="97" r="59" fill="#80c6b4" />
          <circle
            cx="125"
            cy="97"
            r="51"
            fill="#fffaf0"
            stroke="#548c7e"
            strokeWidth="3"
          />
          {Array.from({ length: 12 }, (_, i) => (
            <path
              key={i}
              d="M125 53v7"
              transform={"rotate(" + i * 30 + " 125 97)"}
              stroke="#364d43"
              strokeWidth="3"
            />
          ))}
          <path
            d="M102 84L125 97L149 74"
            stroke="#253f37"
            strokeWidth="6"
            fill="none"
            strokeLinecap="round"
          />
          <circle cx="125" cy="97" r="5" fill="#f48b51" />
          <path d="M61 58Q49 14 105 24ZM153 24Q207 14 196 58Z" fill={fill(4)} />
        </g>
      ) : sku === "LAMP" ? (
        <>
          <path
            d="M107 92L98 148C97 165 164 165 162 148L153 92"
            fill={fill(3)}
          />
          <ellipse cx="130" cy="93" rx="74" ry="14" fill="#efbc62" />
          <path d="M56 94C56 5 204 5 204 94Q130 112 56 94" fill={fill(3)} />
          <path
            d="M81 67Q91 46 120 42"
            fill="none"
            stroke="white"
            strokeWidth="6"
            strokeLinecap="round"
          />
        </>
      ) : sku === "KEYS" ? (
        <g transform="translate(18 86) rotate(-14) skewX(13) scale(1 .83)">
          <rect width="194" height="100" rx="9" fill="#235950" />
          <rect width="194" height="94" rx="8" fill="#89b5aa" />
          {Array.from({ length: 70 }, (_, i) =>
            i > 58 && i < 64 ? null : (
              <rect
                key={i}
                x={6 + (i % 14) * 13}
                y={6 + Math.floor(i / 14) * 17}
                width={i === 58 ? 76 : 11}
                height="14"
                rx="2"
                fill={
                  i === 0 || i === 55
                    ? "#ffa95b"
                    : i % 14 === 0 || i > 55
                      ? "#396c63"
                      : "#fffaf0"
                }
              />
            ),
          )}
        </g>
      ) : (
        <g transform="rotate(7 130 96)">
          <path
            d="M102 71C96 3 164 3 158 71"
            fill="none"
            stroke="#baa080"
            strokeWidth="10"
          />
          <path d="M62 62H196L187 160H72Z" fill={fill(3)} />
          <path
            d="M76 72H184M88 77V152"
            fill="none"
            stroke="#c7af8b"
            strokeDasharray="3 2"
          />
          <text
            x="98"
            y="121"
            fontFamily="Georgia"
            fontSize="23"
            fontStyle="italic"
            fill="#215847"
          >
            Daily.
          </text>
        </g>
      )}
    </svg>
  );
}

export function Scene() {
  return (
    <svg viewBox="0 0 560 225" aria-hidden="true" className="scene">
      <g
        stroke="#142e29"
        strokeWidth="3.4"
        strokeLinejoin="round"
        strokeLinecap="round"
      >
        <ellipse
          cx="300"
          cy="203"
          rx="216"
          ry="17"
          stroke="none"
          fill="#10382f"
        />
        <path d="M72 198H511" stroke="#c3dcc1" strokeWidth="2" />
        <g fill="#fdd25f" stroke="none">
          {[
            [56, 88],
            [275, 37],
            [477, 45],
            [374, 99],
            [125, 38],
          ].map(([x, y], i) => (
            <path
              key={i}
              transform={`translate(${x} ${y}) scale(${i % 2 ? 0.6 : 1})`}
              d="M0 -17Q2 -2 14 0Q2 2 0 17Q-2 2 -14 0Q-2 -2 0 -17"
            />
          ))}
        </g>
        <g transform="translate(122 0)">
          <path d="M8 164L175 164L169 196H8Q-15 183 8 164" fill="#fff6dd" />
          <path
            d="M173 164H7Q-14 181 7 196H173"
            fill="none"
            stroke="#142e29"
            strokeWidth="10"
          />
          <path
            d="M173 164H7Q-14 181 7 196H173"
            fill="none"
            stroke="#ef8151"
            strokeWidth="4"
          />
          <path d="M18 176H97M55 184H158" strokeWidth="1.5" />
          <path d="M40 166V190L50 183L60 190V166" fill="#6aba98" />
          <rect x="13" y="134" width="186" height="28" rx="6" fill="#a3d1a8" />
          <path d="M33 135V161M40 135V161M153 135V161M160 135V161M66 148H125" />
        </g>
        <g transform="translate(162 43) rotate(-6 50 50)">
          <path
            d="M89 25Q151 3 126 57Q115 74 93 61"
            fill="none"
            strokeWidth="17"
          />
          <path
            d="M89 25Q151 3 126 57Q115 74 93 61"
            fill="none"
            stroke="#ffc958"
            strokeWidth="10"
          />
          <path d="M1 14L5 71Q7 90 49 90Q92 90 95 71L99 14Z" fill="#ffcb58" />
          <ellipse cx="50" cy="14" rx="49" ry="11" fill="#ffe7a2" />
          <ellipse
            cx="50"
            cy="15"
            rx="40"
            ry="6"
            fill="#51392c"
            strokeWidth="2"
          />
          <path
            d="M31 44V50M62 44V50M25 59Q45 81 69 59"
            fill="none"
            strokeWidth="4"
          />
          <path
            d="M24 -6Q11 -13 26 -27M50 -8Q38 -17 50 -28"
            stroke="#ffefce"
            strokeWidth="2.7"
            fill="none"
          />
        </g>
        <g transform="translate(328 19)">
          <g fill="#99c988">
            <path d="M74 118Q7 123 -10 52Q61 41 74 118Z" />
            <path d="M73 116Q94 42 156 69Q138 125 73 116Z" />
            <path d="M74 105Q23 43 81 2Q119 60 74 105Z" />
          </g>
          <path d="M74 116L78 38M74 116L14 70M74 116L130 83" fill="none" />
          <path d="M26 111H125L113 169Q75 187 37 169Z" fill="#f08755" />
          <rect x="21" y="104" width="108" height="18" rx="6" fill="#ffae72" />
          <path
            d="M49 138l4 22M68 138l1 25M87 138l-1 25M105 138l-4 22"
            stroke="#ffe7b0"
            strokeWidth="6"
          />
        </g>
        <g transform="translate(255 149) rotate(12)">
          <rect width="105" height="26" rx="13" fill="#f9eaca" />
          <rect width="55" height="26" rx="13" fill="#f9bb40" />
          <path d="M53 2V24" />
        </g>
      </g>
    </svg>
  );
}

const paths: Record<string, string> = {
  bag: "M4 7h16l1 14H3L4 7ZM8 9V6a4 4 0 0 1 8 0v3",
  heart: "M12 21 3 12C-2 5 7 -1 12 6 17 -1 26 5 21 12Z",
  cart: "M2 3H5L8 16H19L22 7H6 M10 20a1 1 0 1 1 -2 0 1 1 0 1 1 2 0M20 20a1 1 0 1 1 -2 0 1 1 0 1 1 2 0",
  search: "M18 10A8 8 0 1 1 2 10A8 8 0 1 1 18 10M16 16L22 22",
  plus: "M5 12H19M12 5V19",
  minus: "M5 12H19",
  close: "M5 5L19 19M19 5L5 19",
  down: "M6 9L12 15L18 9",
  arrow: "M3 12H21M14 5L21 12L14 19",
  sort: "M7 3V21M3 7L7 3L11 7M17 3V21M13 17L17 21L21 17",
  check: "M4 12L10 18L20 6",
};
export function Icon({
  name,
  size = 20,
  solid = false,
}: {
  name: string;
  size?: number;
  solid?: boolean;
}) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      aria-hidden="true"
      fill={solid ? "currentColor" : "none"}
      stroke="currentColor"
      strokeWidth="1.9"
      strokeLinecap="round"
      strokeLinejoin="round"
    >
      <path d={paths[name]} />
    </svg>
  );
}
