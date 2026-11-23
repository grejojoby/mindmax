import MindmaxCore
import SwiftUI

@main
struct MindmaxMacApp: App {
    @State private var model = AppModel()

    var body: some Scene {
        WindowGroup {
            ContentView(model: model)
                .frame(minWidth: 820, minHeight: 520)
        }
    }
}

struct ContentView: View {
    @Bindable var model: AppModel
    @State private var title = ""

    var body: some View {
        NavigationSplitView {
            List(selection: $model.selectedID) {
                ForEach(model.meetings) { meeting in
                    VStack(alignment: .leading, spacing: 2) {
                        Text(meeting.title).lineLimit(1)
                        Text("\(meeting.createdAt.formatted(date: .abbreviated, time: .shortened)) · \(statusText(meeting))")
                            .font(.caption).foregroundStyle(.secondary)
                    }
                    .tag(meeting.id)
                }
            }
            .navigationSplitViewColumnWidth(min: 220, ideal: 260)
            .safeAreaInset(edge: .bottom) { newMeeting }
        } detail: {
            VStack(spacing: 0) {
                if let recording = model.recording {
                    RecordingView(model: model, meeting: recording)
                } else if let meeting = model.selected {
                    MeetingView(model: model, meeting: meeting)
                } else {
                    ContentUnavailableView("No meetings yet", systemImage: "waveform",
                                           description: Text("Audio and transcript stay on this Mac."))
                }
                if let message = model.message {
                    Divider()
                    Text(message).font(.callout).padding(8).frame(maxWidth: .infinity, alignment: .leading)
                        .accessibilityAddTraits(.updatesFrequently)
                }
            }
        }
    }

    private var newMeeting: some View {
        VStack(alignment: .leading, spacing: 8) {
            TextField("Meeting title", text: $title).textFieldStyle(.roundedBorder)
            Button {
                let t = title
                title = ""
                Task { await model.startRecording(title: t) }
            } label: {
                Label("Start recording", systemImage: "record.circle").frame(maxWidth: .infinity)
            }
            .buttonStyle(.borderedProminent)
            .disabled(model.recording != nil)
            Text("Audio and transcript stay on this Mac.").font(.caption).foregroundStyle(.secondary)
        }
        .padding(12)
        .background(.bar)
    }

    private func statusText(_ m: Meeting) -> String {
        switch m.state {
        case .recording: "Recording"
        case .interrupted: "Interrupted · \(clock(m.duration))"
        case .saved:
            m.minutes != nil ? "Minutes ready" : m.transcript != nil ? "Transcript ready" : "Saved · \(clock(m.duration))"
        }
    }
}

struct RecordingView: View {
    @Bindable var model: AppModel
    let meeting: Meeting

    var body: some View {
        VStack(spacing: 20) {
            Spacer()
            Label(model.paused ? "Paused" : "Recording", systemImage: model.paused ? "pause.circle.fill" : "record.circle.fill")
                .font(.title2)
            Text(clock(model.elapsed))
                .font(.system(size: 56, weight: .light, design: .monospaced))
                .accessibilityLabel(model.paused ? "Paused at \(clock(model.elapsed))" : "Recording in progress")
            Text(meeting.title).foregroundStyle(.secondary)
            HStack {
                Button(model.paused ? "Resume" : "Pause") { model.togglePause() }.controlSize(.large)
                Button("Stop recording") { model.stopRecording() }
                    .controlSize(.extraLarge).buttonStyle(.borderedProminent).tint(.red)
            }
            Spacer()
        }
        .frame(maxWidth: .infinity)
    }
}

struct MeetingView: View {
    @Bindable var model: AppModel
    let meeting: Meeting
    @State private var tab = Tab.transcript
    enum Tab: String, CaseIterable { case transcript = "Transcript", summary = "Summary", actions = "Actions", conclusions = "Conclusions" }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(meeting.title).font(.title2.bold())
            controls
            if meeting.transcript == nil, model.busy == nil, meeting.chunks.isEmpty {
                Text("No audio was kept for this meeting.").foregroundStyle(.secondary)
            }
            if meeting.transcript != nil {
                Picker("", selection: $tab) { ForEach(Tab.allCases, id: \.self) { Text($0.rawValue) } }
                    .pickerStyle(.segmented).labelsHidden()
                ScrollView { content.frame(maxWidth: .infinity, alignment: .leading) }
            } else {
                Spacer()
            }
        }
        .padding()
        .alert("Install speech model?", isPresented: $model.needsModelInstall) {
            Button("Download") { Task { await model.transcribe(meeting, installModelFirst: true) } }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text("The on-device model for \(model.speechLocale) is not installed. macOS downloads it from Apple; no meeting audio is sent.")
        }
    }

    private var controls: some View {
        HStack {
            Picker("Spoken language", selection: $model.speechLocale) {
                Text("English (India)").tag("en-IN")
                Text("English (US)").tag("en-US")
                Text("Hindi").tag("hi-IN")
            }.frame(width: 260)
            Button(meeting.transcript == nil ? "Prepare transcript" : "Transcribe again") {
                Task { await model.transcribe(meeting) }
            }
            .disabled(meeting.chunks.isEmpty || model.busy != nil)
            if meeting.transcript != nil {
                Picker("Minutes language", selection: $model.outputLanguage) {
                    Text("English").tag("English"); Text("Hindi").tag("Hindi"); Text("Hinglish").tag("Hinglish")
                }.frame(width: 240)
                Button(meeting.minutes == nil ? "Generate minutes" : "Regenerate") {
                    Task { await model.makeMinutes(meeting) }
                }.disabled(model.busy != nil)
            }
            if let busy = model.busy {
                ProgressView().controlSize(.small)
                Text(busy == .transcribing ? "Preparing transcript" : busy == .minutes ? "Writing minutes" : "Installing model")
                    .foregroundStyle(.secondary)
            }
        }
    }

    @ViewBuilder private var content: some View {
        switch tab {
        case .transcript:
            VStack(alignment: .leading, spacing: 8) {
                ForEach(meeting.transcript?.segments ?? []) { s in
                    HStack(alignment: .firstTextBaseline) {
                        Text(clock(s.start)).font(.caption.monospaced()).foregroundStyle(.secondary)
                        Text(s.text).textSelection(.enabled)
                    }
                }
            }
        case .summary:
            minutesOrHint { m in ForEach(Array(m.summary.enumerated()), id: \.offset) { _, p in item(p.text, p.evidence) } }
        case .actions:
            minutesOrHint { m in
                if m.actionItems.isEmpty { Text("No action items found.").foregroundStyle(.secondary) }
                ForEach(Array(m.actionItems.enumerated()), id: \.offset) { _, a in
                    item(a.task + (a.owner.map { " — \($0)" } ?? "") + (a.deadline.map { " (by \($0))" } ?? ""), a.evidence)
                }
            }
        case .conclusions:
            minutesOrHint { m in
                if m.conclusions.isEmpty { Text("No conclusions found.").foregroundStyle(.secondary) }
                ForEach(Array(m.conclusions.enumerated()), id: \.offset) { _, c in
                    item("\(c.kind.rawValue.capitalized): \(c.text)", c.evidence)
                }
            }
        }
    }

    @ViewBuilder private func minutesOrHint<C: View>(@ViewBuilder _ body: (Minutes) -> C) -> some View {
        if let m = meeting.minutes {
            VStack(alignment: .leading, spacing: 10) {
                body(m)
                Text("Generated on this Mac by \(m.provider). Check against the transcript before relying on it.")
                    .font(.caption).foregroundStyle(.secondary)
            }
        } else {
            Text("Choose Generate minutes to create these from the transcript.").foregroundStyle(.secondary)
        }
    }

    private func item(_ text: String, _ evidence: [String]) -> some View {
        let times = evidence.compactMap { id in meeting.transcript?.segments.first { $0.id == id }.map { clock($0.start) } }
        return VStack(alignment: .leading, spacing: 2) {
            Text(text).textSelection(.enabled)
            Text("Transcript at " + times.joined(separator: ", ")).font(.caption).foregroundStyle(.secondary)
        }
    }
}
