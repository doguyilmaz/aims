import Foundation
import ServiceManagement
import Testing

@testable import AimsUsage

@MainActor
private final class TestLoginItem: LoginItemService {
    var status: SMAppService.Status = .notRegistered
    var afterRegistration: SMAppService.Status = .enabled
    var fail = false
    var actions: [String] = []

    func register() throws {
        actions.append("register")
        if fail { throw CocoaError(.fileWriteNoPermission) }
        status = afterRegistration
    }

    func unregister() throws {
        actions.append("unregister")
        if fail { throw CocoaError(.fileWriteNoPermission) }
        status = .notRegistered
    }
}

@MainActor @Test func openAtLoginFollowsSystemChangesWithoutReregistering() {
    let service = TestLoginItem()
    let model = LoginItemModel(service: service)
    model.refresh()
    #expect(service.actions.isEmpty)
    model.setEnabled(true)
    model.setEnabled(true)
    #expect(model.status == .enabled)
    service.status = .requiresApproval
    model.refresh()
    #expect(model.status == .requiresApproval)
    model.setEnabled(true)
    #expect(service.actions == ["register"])
    service.status = .enabled
    model.refresh()
    model.setEnabled(false)
    #expect(model.status == .notRegistered)
    #expect(service.actions == ["register", "unregister"])
}

@MainActor @Test func openAtLoginReflectsPendingApprovalAndUnavailableService() {
    let service = TestLoginItem()
    service.afterRegistration = .requiresApproval
    let model = LoginItemModel(service: service)
    model.setEnabled(true)
    #expect(model.status == .requiresApproval)
    #expect(model.errorMessage == nil)
    service.status = .notFound
    model.setEnabled(true)
    #expect(model.status == .notFound)
    #expect(service.actions == ["register"])
}

@MainActor @Test func openAtLoginKeepsActualStateOnFailureAndAllowsRetry() {
    let service = TestLoginItem()
    let model = LoginItemModel(service: service)
    service.fail = true
    model.setEnabled(true)
    #expect(model.status == .notRegistered)
    #expect(model.errorMessage != nil)
    service.fail = false
    model.setEnabled(true)
    #expect(model.errorMessage == nil)
    service.fail = true
    model.setEnabled(false)
    #expect(model.status == .enabled)
    #expect(model.errorMessage != nil)
}
