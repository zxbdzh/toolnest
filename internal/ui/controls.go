package ui

import (
	"math"
	"time"

	native "github.com/egoist/mygo/ui"
)

const (
	controlHeight       = float32(32)
	controlRadius       = float32(8)
	panelRadius         = float32(10)
	listRowHeight       = float32(48)
	tableRowHeight      = float32(34)
	baseControlTextSize = float32(14)
)

type buttonKind int

const (
	buttonSecondary buttonKind = iota
	buttonPrimary
	buttonQuiet
	buttonDanger
)

type controlOptions struct {
	key       any
	label     string
	icon      *native.SVG
	textColor native.Color
	fillWidth bool
	disabled  bool
	height    float32
}

// 三档字号只调整相对字阶，不改控件高度；标准档比上一版 17 DIP 收小一档。
// 每个 Text 都显式按当前主题取字号，因此设置保存后同一帧即可完整生效。
func textSize(context *native.Context) float32 {
	return max(13, context.Theme().FontSize)
}

func detailSize(context *native.Context) float32 { return max(12, context.Theme().FontSize-1.5) }

func sectionSize(context *native.Context) float32 { return max(14, context.Theme().FontSize+3) }

func pageTitleSize(context *native.Context) float32 { return max(15, context.Theme().FontSize+1.5) }
func numericSize(context *native.Context) float32   { return max(22, context.Theme().FontSize+11) }

func controlTextSize(context *native.Context) float32 { return textSize(context) }

// controlButton 用 ButtonBase 接管外观，同时保留 MyGo 的点击、键盘和可访问语义。
// 三种外观：白底细边的次要按钮、蓝色实底的主要按钮、无底色的文字按钮；不叠渐变和阴影。
func controlButton(context *native.Context, kind buttonKind, text string, options controlOptions) native.Element {
	theme := context.Theme()
	size := controlTextSize(context)
	if options.key != nil {
		context.Key(options.key)
	}
	accessible := options.label
	if accessible == "" {
		accessible = text
	}
	height := options.height
	if height <= 0 {
		height = controlHeight
	}
	radius := min(controlRadius, height/2)
	button := native.ButtonBase(context).Label(accessible).Height(height).Padding(0, 13).Gap(7).Radius(radius).
		AlignItems(native.Center).Justify(native.Center).FontSize(size).FontWeight(500).
		Disabled(options.disabled).DimDisabled(false).FocusRing(false)
	if options.fillWidth {
		button.FillWidth()
	}

	base, foreground, border := theme.Surface, theme.Text, theme.Border
	hover, pressed, ring := theme.SurfaceHover, theme.SurfacePressed, theme.Accent
	switch kind {
	case buttonPrimary:
		base, foreground, border = theme.Accent, theme.AccentText, native.Transparent
		hover, pressed, ring = theme.AccentHover, theme.AccentPressed, theme.AccentText
	case buttonQuiet:
		base, foreground, border = native.Transparent, theme.Text, native.Transparent
		hover, pressed = theme.SurfaceHover, theme.SurfacePressed
	case buttonDanger:
		base, foreground, border = native.Transparent, theme.Danger, theme.Danger.Alpha(0.45)
		hover, pressed, ring = theme.Danger.Alpha(0.08), theme.Danger.Alpha(0.14), theme.Danger
	}
	if options.textColor != (native.Color{}) {
		foreground = options.textColor
	}
	if options.disabled {
		base, foreground, border = native.Transparent, theme.TextMuted.Alpha(0.75), theme.Border
	}
	switch {
	case options.disabled:
	case button.Pressed():
		base = pressed
	case button.Hovered():
		base = hover
	}
	button.Background(base).Border(1, border).TextColor(foreground)
	pressScale := float32(1)
	if button.Pressed() && !options.disabled {
		pressScale = 0.965
	}
	// 使用可中断的无回弹弹簧；细微按压不参与布局计算，不推动周围控件。
	button.AnimatePose(native.Pose{Scale: pressScale}, native.Animation{Spring: native.SpringOptions{Duration: 180 * time.Millisecond}})
	transition := colorTransition(context)
	if button.Pressed() {
		// 按下即时到位：弹簧字段优先于时长，必须一并清空。
		transition.Animation, transition.Duration = nil, -1
	}
	button.Transition(transition)
	if button.FocusVisible() {
		// 键盘焦点画 2px 内描边，鼠标点击不显示。
		button.Draw(func(painter *native.Painter, bounds native.Rect) {
			painter.Stroke(native.Rect{X: bounds.X + 1, Y: bounds.Y + 1, W: bounds.W - 2, H: bounds.H - 2}, ring, radius-1, 2)
		})
	}
	button.Children(func() {
		if options.icon != nil {
			native.Icon(context, options.icon).Width(16).Height(16).TextColor(foreground)
		}
		// 可见文字保持简洁，辅助名称由 ButtonBase.Label 提供；两者不互相覆盖。
		swapText(context, "label", text).FontSize(size).TextColor(foreground).SingleLine()
	})
	return button
}

// iconButton 把行内“查看”从实心矩形收为方形幽灵按钮；Label 仍是完整可访问名称。
// hover 仅淡入底色，不在选中行里再叠一块不透明白卡。
func iconButton(context *native.Context, icon *native.SVG, options controlOptions) native.Element {
	theme := context.Theme()
	if options.key != nil {
		context.Key(options.key)
	}
	height := options.height
	if height <= 0 {
		height = 32
	}
	button := native.ButtonBase(context).Label(options.label).Width(height).Height(height).Radius(controlRadius).
		AlignItems(native.Center).Justify(native.Center).Disabled(options.disabled).DimDisabled(false).FocusRing(false).
		Transition(colorTransition(context))
	base := native.Transparent
	foreground := theme.TextMuted
	if options.textColor != (native.Color{}) {
		foreground = options.textColor
	}
	if button.Pressed() && !options.disabled {
		base = theme.SurfacePressed.Alpha(0.75)
	} else if button.Hovered() && !options.disabled {
		base = theme.SurfaceHover.Alpha(0.82)
	}
	button.Background(base)
	if options.disabled {
		foreground = theme.TextMuted.Alpha(0.75)
	}
	if button.FocusVisible() {
		button.Draw(func(painter *native.Painter, bounds native.Rect) {
			painter.Stroke(bounds, theme.Accent, controlRadius, 1)
		})
	}
	button.Children(func() {
		native.Icon(context, icon).Width(16).Height(16).TextColor(foreground)
	})
	return button
}

func secondaryButton(context *native.Context, text string, options controlOptions) native.Element {
	return controlButton(context, buttonSecondary, text, options)
}

func primaryButton(context *native.Context, text string, options controlOptions) native.Element {
	return controlButton(context, buttonPrimary, text, options)
}

func dangerButton(context *native.Context, text string, options controlOptions) native.Element {
	return controlButton(context, buttonDanger, text, options)
}

func quietButton(context *native.Context, text string, options controlOptions) native.Element {
	return controlButton(context, buttonQuiet, text, options)
}

func subtleButton(context *native.Context, text string, options controlOptions) native.Element {
	if options.textColor == (native.Color{}) {
		options.textColor = context.Theme().TextMuted
	}
	return controlButton(context, buttonQuiet, text, options)
}

// compactAction 是列表/表格行的统一行内入口：无边框、同高、同图标尺寸。
// 与页内主按钮分开，避免每个列表行再出现一块白色矩形。
func compactAction(context *native.Context, text string, options controlOptions) native.Element {
	if options.icon == nil {
		options.icon = chevronRightIcon
	}
	options.height = 28
	options.textColor = context.Theme().TextMuted
	return controlButton(context, buttonQuiet, text, options)
}

// textField 统一普通输入框与搜索框的边界、底色和字阶；焦点仍由 MyGo 绘制。
// textField 统一普通输入框与搜索框：白底、细边、圆角；焦点仍由 MyGo 绘制。
func textField(context *native.Context, field native.Element) native.Element {
	theme := context.Theme()
	return field.Height(controlHeight).Padding(0, 11).Radius(controlRadius).FontSize(controlTextSize(context)).
		Border(1, theme.Border).Background(theme.Surface).TextColor(theme.Text).
		Transition(colorTransition(context))
}

func searchField(context *native.Context, key any, value *string, placeholder, label string) native.Element {
	field := native.SearchField(context.Key(key), value).Placeholder(placeholder).Label(label)
	return textField(context, field).MinWidth(0)
}

func textInput(context *native.Context, key any, value *string, placeholder, label string) native.Element {
	field := native.TextInput(context.Key(key), value).Placeholder(placeholder).Label(label)
	return textField(context, field).MinWidth(150)
}

func numberInput(context *native.Context, key any, value *float64, minimum, maximum float64, label string) native.Element {
	field := native.NumberInput(context.Key(key), value, minimum, maximum, 1).Label(label)
	return textField(context, field).Width(104)
}

// 紧凑分段：浅灰轨道加凸起滑块，滑块平移并按速度拉长；轨道显式收口，不被拉伸成横贯整页的空白条。
func segmentedControl(context *native.Context, key any, selected *int, labels ...string) bool {
	theme := context.Theme()
	size := controlTextSize(context)
	const inset, border, radius = 2, 1, controlRadius
	const contentInset = inset + border
	segmentWidth := float32(68)
	for _, label := range labels {
		width, _ := context.MeasureText(0, native.Span{Text: label, Size: size, Weight: 500})
		segmentWidth = max(segmentWidth, width+24)
	}
	before := *selected
	parts := native.SegmentedBase(context.Key(key), selected, len(labels))
	position := parts.Track.AnimateTo("selection-position", float32(*selected), native.Animation{Spring: native.SpringOptions{Duration: 200 * time.Millisecond}})
	// 轨道、按钮和滑块共用完整段宽；边框也计入起点，避免每切一段累积几像素偏差。
	parts.Track.Width(segmentWidth*float32(len(labels))+2*contentInset).Height(controlHeight).
		AlignSelf(native.Start).Shrink(0).Gap(0).Padding(inset).Radius(controlRadius).
		Background(theme.Border).Border(border, theme.Border).FocusRing(false).Label(labels[*selected])
	parts.Track.Draw(func(painter *native.Painter, bounds native.Rect) {
		// 滑块沿运动方向拉长，到位后回到段宽；两端收在轨道内，不越出圆角。
		stretch := selectionStretch(parts.Track.Velocity("selection-position")*segmentWidth) / 2
		left := max(bounds.X+contentInset+position*segmentWidth-stretch, bounds.X+border)
		right := min(bounds.X+contentInset+(position+1)*segmentWidth+stretch, bounds.X+bounds.W-border)
		pill := native.Rect{X: left, Y: bounds.Y + contentInset, W: right - left, H: bounds.H - 2*contentInset}
		painter.Fill(native.Rect{X: pill.X, Y: pill.Y + 1, W: pill.W, H: pill.H}, native.Hex("#132033").Alpha(0.1), radius)
		painter.Fill(pill, raisedColor(theme), radius)
	}).Children(func() {
		for index, label := range labels {
			segment := parts.Segment(index).Width(segmentWidth).Height(controlHeight - 2*contentInset).Shrink(0).Padding(0).
				Radius(radius).AlignItems(native.Center).Justify(native.Center).FocusRing(false)
			if segment.Pressed() && index != *selected {
				segment.Background(theme.SurfacePressed)
			}
			segment.Children(func() {
				weight := 400
				if index == *selected {
					weight = 500
				}
				native.Text(context, label).FontSize(size).FontWeight(weight).TextColor(theme.Text).SingleLine()
			})
		}
	})
	return *selected != before
}

func surfacePanel(context *native.Context, key any) native.Element {
	// 无稳定身份的局部分组不占用 Context.Key；只有页面级容器才需要显式 key。
	panelContext := context
	if key != nil {
		panelContext = context.Key(key)
	}
	theme := context.Theme()
	return native.Column(panelContext).FillWidth().Padding(0, 16).Gap(4).
		Border(1, theme.Border).Radius(panelRadius).Background(panelColor(theme)).TextColor(theme.Text)
}

func sectionPanel(context *native.Context, key any) native.Element {
	// 普通分组沿用工作面的材质，不嵌套带阴影的独立玻璃卡。
	return sectionSurface(context, key)
}

// compactPanel 让内容型分组随实际行高收口，避免少量列表被拉成整屏白盒；
// 父容器 Grow(1) 时，横向宽度仍由 FillWidth 保持，纵向只给一个很大的上限。
func compactPanel(context *native.Context, key any) native.Element {
	return sectionSurface(context, key).MaxHeight(10000)
}

// listRows 返回带 1px 行间分隔线的连续列表；外层容器与行分别占满宽度。
// 这样调用方既能把它放进 Grow(1) 的两列布局，也不会把标题挤成竖排。
func listRows(context *native.Context, key any) native.Element {
	return native.Column(context.Key(key)).FillWidth().Dividers(1, context.Theme().Border)
}

// dataTable 把 above（搜索条，可为空）和表头固定在 top（距页面滚动容器顶边的距离）：它们画成
// 不透明的一块，用负外边距把原生表头盖住，行从它下面穿过；表格放进横向滚动容器，表头跟着它横向移动。
// 返回的仍是原生表格，保留键盘和选中。
// measured 记录这张表所在分栏上一帧的宽度（可为空）：宽窗下表格按它铺满，窄窗仍按各列之和横向滚动。
func dataTable(context *native.Context, key string, state *native.ListState, columns []native.TableColumn, rows int, top, cellHeight float32, measured *float32, above func(), cell func(int, int)) native.Element {
	theme := context.Theme()
	headHeight, padding := theme.Space(8), theme.Space(2.5)
	var width float32
	for _, column := range columns {
		// 宽度为 0 的列按最小宽度计入横向滚动范围，宽窗下再分掉剩余空间。
		width += max(column.Width, column.MinWidth)
	}
	tableHeight := 3 + headHeight + float32(rows)*(cellHeight+2*theme.Space(1.5))
	var table native.Element
	card := native.Column(context.Key(key + "-card")).FillWidth()
	if measured != nil {
		// 横向滚动容器里的内容按自身宽度排布，量不到视口；这里记下卡片宽度并要一帧，让下一帧铺满。
		card.Draw(func(painter *native.Painter, bounds native.Rect) {
			if math.Abs(float64(bounds.W-*measured)) > 0.5 {
				*measured = bounds.W
				context.Invalidate()
			}
		})
	}
	card.Children(func() {
		// 表头必须先于横向滚动容器创建：子元素按创建顺序排布，先建滚动容器会把表头挤到表格下面。
		head := native.Column(context.Key(key + "-head")).FillWidth().Gap(5).Sticky().Top(top).Background(contentColor(theme))
		head.Children(func() {
			if above != nil {
				above()
			}
			native.Row(context).FillWidth().Height(headHeight+1).Clip().
				Background(panelColor(theme)).Border(1, theme.Border).
				Radius(panelRadius, panelRadius, 0, 0).Children(func() {
				for _, column := range columns {
					label := native.Text(context, column.Title).Padding(0, padding).
						FontSize(detailSize(context)).FontWeight(500).TextColor(theme.TextMuted).SingleLine()
					if column.Width > 0 {
						label.Width(column.Width)
					} else {
						label.Grow(1).MinWidth(column.MinWidth)
					}
				}
			})
		})
		scroller := native.ScrollHorizontal(context.Key(key+"-x")).FillWidth().Margin(-headHeight, 0, 0, 0)
		head.ScrollWith(scroller)
		scroller.Children(func() {
			// 显式给高：原生表格在无高度约束时首帧按最小行高估算，放进整页滚动会先矮一截再跳变。
			// 高度 = 边框 2 + 表头 + 表头分隔线 1 + 每行（单元格内容 + 上下内边距）。
			// 最小宽度 = 各列之和，窄窗时横向滚动；行保持 FillWidth，实测改成显式宽度后横向滚轮不再落到这个滚动容器。
			row := native.Row(context).FillWidth()
			if measured != nil && *measured > width {
				// 宽窗按上一帧量到的分栏宽度铺满，最后一列分掉剩余空间。
				row.Width(*measured)
			}
			row.Children(func() {
				table = native.Table(context.Key(key), state, columns, rows, cell).MinWidth(width).Grow(1).
					Height(tableHeight).
					Background(panelColor(theme)).Border(1, theme.Border).Radius(panelRadius).
					Dividers(1, theme.Border)
			})
		})
		// 原生表头留在流里：固定块被滚动顶下去时它会从上方露出来，用同色遮罩盖住。
		// 负的上外边距把遮罩挪回表头位置，正的下外边距把这一行占的高度还原。
		native.Row(context).FillWidth().Height(headHeight).Margin(-tableHeight, 0, tableHeight-headHeight, 0).Background(contentColor(theme))
	})
	return table
}

// adaptiveTable 让少量行按内容高度收口，避免三行快照下面留出整屏空白。
// 高度包含表头、单元格上下内边距和 1px 分隔线；超过阈值时仍交给表格自身滚动。
func adaptiveTable(context *native.Context, key any, state *native.ListState, columns []native.TableColumn, rows, maxRows int, rowHeight float32, cell func(int, int)) native.Element {
	theme := context.Theme()
	table := native.Table(context.Key(key), state, columns, rows, cell).FillWidth().MinHeight(0).
		Background(panelColor(theme)).Border(1, theme.Border).Radius(panelRadius).
		Dividers(1, theme.Border)
	if rows <= maxRows {
		// 表头固定一行，数据行按实际内容高度；另留 4px 边界避免末行被裁。
		// 原生表格的单元格有固定上下内边距；表头与每行一起计算，避免高行被摘要区覆盖。
		table.Height(theme.Space(8) + float32(rows)*(rowHeight+theme.Space(5)) + 3)
	} else {
		table.Grow(1)
	}
	return table
}

func tableCellText(context *native.Context, text string, mono bool, muted bool) {
	element := native.Text(context, text).FontSize(controlTextSize(context)).SingleLine().Height(tableRowHeight - 10).Tooltip(text)
	if mono {
		element.Font("Cascadia Mono")
	}
	if muted {
		element.TextColor(context.Theme().TextMuted)
	}
}

// tag 是行内的来源或状态小标签：浅灰底、常规字重，不和标题抢层级。
func tag(context *native.Context, text string) native.Element {
	theme := context.Theme()
	return native.Text(context, text).FontSize(detailSize(context)).TextColor(theme.TextMuted).
		Padding(1, 6).Radius(4).Background(theme.SurfaceHover)
}
