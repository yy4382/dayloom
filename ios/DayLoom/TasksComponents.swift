import SwiftUI

enum TasksStyle {
    static let accent = Color(red: 0.68, green: 0.30, blue: 0.18)
    static let paper = Color(uiColor: .systemGroupedBackground)
}

enum TasksCalendar {
    static func logicalDay(_ date: Date = Date()) -> String {
        day(Calendar.current.date(byAdding: .hour, value: -4, to: date) ?? date)
    }

    static func day(_ date: Date) -> String {
        let formatter = DateFormatter()
        formatter.locale = Locale(identifier: "en_US_POSIX")
        formatter.dateFormat = "yyyy-MM-dd"
        return formatter.string(from: date)
    }

    static func date(from day: String) -> Date? {
        let formatter = DateFormatter()
        formatter.locale = Locale(identifier: "en_US_POSIX")
        formatter.dateFormat = "yyyy-MM-dd"
        return formatter.date(from: day)
    }

    static func label(for day: String, relativeTo logicalDate: String = logicalDay()) -> String {
        if day == logicalDate { return "今天" }
        guard let selectedDate = date(from: day), let base = date(from: logicalDate) else { return day }
        if Calendar.current.dateComponents([.day], from: base, to: selectedDate).day == 1 { return "明天" }
        return selectedDate.formatted(.dateTime.month().day().weekday(.abbreviated))
    }
}

extension TaskStatus {
    var title: String {
        switch self {
        case .inbox: return "收件箱"
        case .todo: return "待办"
        case .next: return "下一步"
        case .waiting: return "等待"
        case .someday: return "以后再做"
        case .done: return "已完成"
        case .canceled: return "已取消"
        case .active: return "进行中"
        case .archived: return "已归档"
        }
    }
}

extension TaskList {
    var title: String {
        switch self {
        case .next: return "下一步"
        case .inbox: return "收件箱"
        case .scheduled: return "计划"
        case .projects: return "项目与领域"
        case .status(let status): return status.title
        case .project: return "项目"
        case .saved: return "清单"
        }
    }

    var symbol: String {
        switch self {
        case .next: return "arrow.right.circle"
        case .inbox: return "tray"
        case .scheduled: return "calendar"
        case .projects, .project: return "folder"
        case .saved: return "line.3.horizontal.decrease.circle"
        case .status(let status):
            switch status {
            case .waiting: return "hourglass"
            case .someday: return "archivebox"
            case .done, .canceled, .archived: return "checkmark.circle"
            default: return "list.bullet"
            }
        }
    }
}

struct TaskRow: View {
    let task: TaskItem
    @ObservedObject var store: TasksStore
    var showProjects = true
    var logicalDate = TasksCalendar.logicalDay()
    var showsDisclosure = false
    var onOpen: () -> Void
    @State private var pendingCompletion = false
    @State private var confirmCompletion = false
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    private var isDone: Bool { task.status.isFinished || pendingCompletion }
    private var isBusy: Bool { pendingCompletion || store.inFlightIDs.contains(task.id) }
    private var accessibilityDetails: String {
        var details = [task.status.title]
        if showProjects { details.append(contentsOf: store.parentNames(for: task)) }
        if let day = task.scheduledDate { details.append("计划 \(TasksCalendar.label(for: day, relativeTo: logicalDate))") }
        if let due = task.dueAt { details.append("\(due.formatted(date: .abbreviated, time: .shortened)) 截止") }
        return details.joined(separator: "，")
    }

    var body: some View {
        HStack(alignment: .top, spacing: 4) {
            if task.lifecycle == .ongoing {
                Button(action: onOpen) {
                    Image(systemName: "folder")
                        .font(.system(size: 21, weight: .regular))
                        .foregroundStyle(TasksStyle.accent)
                        .frame(width: 44, height: 44)
                }
                .accessibilityLabel("打开领域 \(task.title)")
            } else {
                Button(action: requestCompletion) {
                    Image(systemName: task.status == .canceled ? "xmark.circle" : (isDone ? "checkmark.circle.fill" : "circle"))
                        .font(.system(size: 24, weight: .light))
                        .foregroundStyle(isDone ? TasksStyle.accent : Color.secondary.opacity(0.6))
                        .frame(width: 44, height: 44)
                        .contentTransition(.symbolEffect(.replace))
                }
                .disabled(isBusy)
                .accessibilityLabel(isDone ? "重新打开 \(task.title)" : "完成 \(task.title)")
                .accessibilityHint("只更改这个任务的状态")
            }

            Button(action: onOpen) {
                VStack(alignment: .leading, spacing: 7) {
                    Text(task.title)
                        .font(.body)
                        .foregroundStyle(isDone ? Color.secondary : Color.primary)
                        .strikethrough(isDone, color: .secondary)
                        .multilineTextAlignment(.leading)
                        .fixedSize(horizontal: false, vertical: true)
                    if showProjects, !store.parentNames(for: task).isEmpty {
                        Label(store.parentNames(for: task).joined(separator: " · "), systemImage: "folder")
                            .font(.caption)
                            .foregroundStyle(.secondary)
                            .multilineTextAlignment(.leading)
                    }
                    if let due = task.dueAt {
                        let reference = logicalDate == TasksCalendar.logicalDay() ? Date() : (TasksCalendar.date(from: logicalDate) ?? Date())
                        let overdue = due < reference && !task.status.isFinished
                        Label("\(overdue ? "已逾期 · " : "")\(due.formatted(.dateTime.month().day().hour().minute())) 截止", systemImage: overdue ? "exclamationmark.circle" : "flag")
                            .font(.caption)
                            .foregroundStyle(overdue ? Color.red : Color.secondary)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                    if let day = task.scheduledDate {
                        Label("计划 \(TasksCalendar.label(for: day, relativeTo: logicalDate))", systemImage: "calendar")
                            .font(.caption)
                            .foregroundStyle(.secondary)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.vertical, 12)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(task.title)
            .accessibilityValue(accessibilityDetails)
            .accessibilityHint(task.lifecycle == .ongoing || showsDisclosure ? "打开子任务" : "展开任务详情")
            .accessibilityActions {
                if task.lifecycle == .finite {
                    Button(isDone ? "重新打开" : "完成", action: requestCompletion)
                }
            }

            if task.priority > 0 {
                Text(String(repeating: "!", count: min(task.priority, 3)))
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(TasksStyle.accent)
                    .padding(.top, 15)
                    .accessibilityLabel("优先级 \(task.priority)")
            }
            if showsDisclosure {
                Image(systemName: "chevron.right")
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(.tertiary)
                    .padding(.top, 16)
                    .accessibilityHidden(true)
            }
        }
        .buttonStyle(.plain)
        .padding(.trailing, 16)
        .alert("完成这个项目？", isPresented: $confirmCompletion) {
            Button("完成项目") { finish() }
            Button("取消", role: .cancel) { }
        } message: {
            Text("还有未完成的子任务。它们会保留原来的状态，在其他项目中的共享任务也不会改变。")
        }
    }

    private func requestCompletion() {
        guard !isBusy, task.lifecycle == .finite else { return }
        if task.status.isFinished {
            var draft = TaskDraft(task: task)
            draft.status = .todo
            Task { _ = await store.update(task: task, draft: draft) }
        } else if store.hasUnfinishedChildren(task) {
            confirmCompletion = true
        } else {
            finish()
        }
    }

    private func finish() {
        withAnimation(reduceMotion ? nil : .easeInOut(duration: 0.2)) { pendingCompletion = true }
        Task {
            try? await Task.sleep(for: .milliseconds(400))
            _ = await store.complete(task)
            pendingCompletion = false
        }
    }
}

struct TaskCompletionUndoBar: View {
    @ObservedObject var store: TasksStore

    var body: some View {
        if let undo = store.undoCompletion {
            HStack(spacing: 12) {
                Image(systemName: "checkmark.circle.fill")
                    .foregroundStyle(TasksStyle.accent)
                Text("已完成 \(undo.title)")
                    .font(.subheadline)
                    .lineLimit(2)
                Spacer(minLength: 0)
                Button("撤销") { Task { _ = await store.undo() } }
                    .font(.subheadline.weight(.semibold))
                    .disabled(store.isSaving)
                    .accessibilityLabel("撤销完成 \(undo.title)")
            }
            .padding(16)
            .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 18))
            .overlay(RoundedRectangle(cornerRadius: 18).stroke(Color.primary.opacity(0.06)))
            .padding(.horizontal, 20)
            .accessibilityElement(children: .contain)
        }
    }
}

struct TasksErrorBanner: View {
    let message: String
    var retry: (() -> Void)?

    var body: some View {
        HStack(alignment: .top, spacing: 10) {
            Image(systemName: "exclamationmark.circle").foregroundStyle(.orange)
            Text(message).font(.subheadline).frame(maxWidth: .infinity, alignment: .leading)
            if let retry { Button("重试", action: retry).font(.subheadline.weight(.semibold)) }
        }
        .padding(16)
        .background(Color.orange.opacity(0.08), in: RoundedRectangle(cornerRadius: 16))
        .accessibilityElement(children: .contain)
    }
}
