import Foundation
import Testing
@testable import TroyCore

@Suite struct ClaimTests {
    @Test func claimingAndLeaving() throws {
        let dir = TempDir()
        let first = try dir.store("codex/a1f")
        let second = try dir.store("claude-code/9f2")
        let p = try first.makeProject()
        let r = try first.add(p, "work")

        let claimed = try first.update(id: r.id, RecordPatch(status: .doing))
        #expect(claimed.record.status == .doing)
        #expect(claimed.record.summary.assignee == "codex/a1f")
        #expect(claimed.record.summary.claimedAt != nil)

        // Same agent again: nothing to write.
        let again = try first.update(id: r.id, RecordPatch(status: .doing))
        #expect(!again.changed)
        #expect(again.record.summary.claimedAt == claimed.record.summary.claimedAt)

        let error = thrown { _ = try second.update(id: r.id, RecordPatch(status: .doing)) }
        #expect(error?.isConflict == true)
        #expect(error?.message.contains("codex/a1f") == true)
        #expect(error?.message.contains("#\(r.id)") == true)
        // The message says when the claim was made: "claimed just now", "claimed 2h ago".
        #expect(error?.message.contains("claimed just now") == true)
        #expect(try second.record(id: r.id).summary.assignee == "codex/a1f")

        // Other changes by another agent are not claims.
        #expect(try second.update(id: r.id, RecordPatch(title: "renamed")).record.summary.assignee == "codex/a1f")

        let taken = try second.update(id: r.id, RecordPatch(status: .doing, takeover: true))
        #expect(taken.changed)
        #expect(taken.record.summary.assignee == "claude-code/9f2")

        let done = try second.update(id: r.id, RecordPatch(status: .done))
        #expect(done.record.status == .done)
        #expect(done.record.summary.assignee == nil)
        #expect(done.record.summary.claimedAt == nil)

        // Free again: anyone can claim.
        #expect(try first.update(id: r.id, RecordPatch(status: .doing)).record.summary.assignee == "codex/a1f")
        let released = try first.update(id: r.id, RecordPatch(status: .open))
        #expect(released.record.summary.assignee == nil && released.record.summary.claimedAt == nil)
    }

    /// A record another agent is working on stays in the project that agent reads.
    @Test func aHeldRecordIsNotMovedWithoutATakeover() throws {
        let dir = TempDir()
        let first = try dir.store("codex/a1f")
        let second = try dir.store("claude-code/9f2")
        let from = try first.makeProject("from")
        let to = try first.makeProject("to")
        let held = try first.add(from, "work", status: .doing)
        let free = try first.add(from, "note", kind: .note)

        let error = thrown { _ = try second.update(id: held.id, RecordPatch(title: "renamed", projectID: to.id)) }
        #expect(error?.isConflict == true)
        #expect(error?.message.contains("#\(held.id) is in progress by codex/a1f") == true)
        #expect(error?.message.contains("so it stays in its project") == true)
        // Nothing of the patch was written.
        let untouched = try second.record(id: held.id)
        #expect(untouched.projectID == from.id && untouched.title == "work")

        // Its holder moves it, and so does anyone who says takeover; the claim stays as it was.
        let own = try first.update(id: held.id, RecordPatch(projectID: to.id))
        #expect(own.changed && own.movedFrom == from.id && own.record.projectID == to.id)
        let back = try second.update(id: held.id, RecordPatch(projectID: from.id, takeover: true))
        #expect(back.movedFrom == to.id && back.record.summary.assignee == "codex/a1f")
        // A record nobody holds moves freely, and a move to where it is writes nothing.
        #expect(try second.update(id: free.id, RecordPatch(projectID: to.id)).movedFrom == from.id)
        let same = try second.update(id: free.id, RecordPatch(projectID: to.id))
        #expect(!same.changed && same.movedFrom == nil)
        #expect(try second.update(id: free.id, RecordPatch(title: "renamed")).movedFrom == nil)
        #expect(thrown { _ = try second.update(id: free.id, RecordPatch(projectID: 999)) }?.isNotFound == true)
        // The history says where it came from, who moved it and when. The record keeps the time
        // its content last changed: moved records do not stand above a project's latest work.
        let before = try second.record(id: free.id).summary.updatedAt
        Thread.sleep(forTimeInterval: 0.02)
        let again = try second.update(id: free.id, RecordPatch(projectID: from.id))
        #expect(again.movedFrom == to.id && again.record.summary.updatedAt == before)
        let moves = try second.versions(of: free.id).filter { $0.projectID != nil }
        #expect(moves.first?.projectID == to.id && moves.first?.actor == "claude-code/9f2")
        #expect(moves.first.map { $0.changedAt > before } == true)
        #expect(try second.update(id: free.id, RecordPatch(projectID: to.id)).record.rev == again.record.rev + 1)
        // Moved and changed in one go is a change like any other.
        let both = try second.update(id: free.id, RecordPatch(tags: ["moved"], projectID: from.id))
        #expect(both.record.summary.updatedAt > before)
        _ = try second.update(id: free.id, RecordPatch(projectID: to.id))
        #expect(try second.versions(of: free.id).contains { $0.projectID == from.id })

        // An archived project takes nothing, and the rest of the patch is not written either.
        _ = try first.updateProject(id: from.id, status: .archived)
        let closed = thrown { _ = try second.update(id: free.id, RecordPatch(title: "again", projectID: from.id)) }
        #expect(closed?.isConflict == true && closed?.message.contains("is archived") == true)
        let kept = try second.record(id: free.id)
        #expect(kept.projectID == to.id && kept.title == "renamed")
    }

    @Test func creatingAsDoingClaimsForTheCreator() throws {
        let store = try Store(path: ":memory:", agent: "codex/1")
        let p = try store.makeProject()
        let r = try store.add(p, "straight to work", status: .doing)
        #expect(r.summary.assignee == "codex/1")
        #expect(r.summary.claimedAt != nil)
        let done = try store.add(p, "done already", status: .done)
        #expect(done.summary.assignee == nil)
    }

    @Test func staleClaimsStillConflictAndShowTheirAge() throws {
        let dir = TempDir()
        let first = try dir.store("a")
        let second = try dir.store("b")
        let p = try first.makeProject()
        let r = try first.add(p, "old", status: .doing)
        try first.sql("UPDATE records SET claimed_at = claimed_at - 7200000")
        let error = thrown { _ = try second.update(id: r.id, RecordPatch(status: .doing)) }
        #expect(error?.message.contains("2h") == true)
    }
}
