export namespace appsettings {
	
	export class Settings {
	    gid: Record<string, string>;
	    zalo: Record<string, string>;
	    reminder: Record<string, string>;
	    haravan: Record<string, string>;
	    misa: Record<string, string>;
	    misa_routing: Record<string, string>;
	    warehouse: Record<string, string>;
	    outlook: Record<string, string>;
	
	    static createFrom(source: any = {}) {
	        return new Settings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.gid = source["gid"];
	        this.zalo = source["zalo"];
	        this.reminder = source["reminder"];
	        this.haravan = source["haravan"];
	        this.misa = source["misa"];
	        this.misa_routing = source["misa_routing"];
	        this.warehouse = source["warehouse"];
	        this.outlook = source["outlook"];
	    }
	}

}

export namespace main {
	
	export class IntakeStatus {
	    enabled: boolean;
	    intervalMinutes: number;
	    lastCheck: string;
	    lastError: string;
	    inFlight: boolean;
	    account: string;
	
	    static createFrom(source: any = {}) {
	        return new IntakeStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.intervalMinutes = source["intervalMinutes"];
	        this.lastCheck = source["lastCheck"];
	        this.lastError = source["lastError"];
	        this.inFlight = source["inFlight"];
	        this.account = source["account"];
	    }
	}
	export class MisaPushJob {
	    key: string;
	    po: string;
	    routeKey: string;
	    branch: string;
	    excelRows: number[];
	
	    static createFrom(source: any = {}) {
	        return new MisaPushJob(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.po = source["po"];
	        this.routeKey = source["routeKey"];
	        this.branch = source["branch"];
	        this.excelRows = source["excelRows"];
	    }
	}
	export class MisaRouteInfo {
	    key: string;
	    label: string;
	    branch: string;
	
	    static createFrom(source: any = {}) {
	        return new MisaRouteInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.label = source["label"];
	        this.branch = source["branch"];
	    }
	}
	export class MisaRouteInput {
	    system: string;
	    customerCode: string;
	    shipTo: string;
	
	    static createFrom(source: any = {}) {
	        return new MisaRouteInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.system = source["system"];
	        this.customerCode = source["customerCode"];
	        this.shipTo = source["shipTo"];
	    }
	}
	export class TMDTComboEntry {
	    key: string;
	    product: string;
	    variant: string;
	    combo: string;
	    tp: string[];
	    sl: string[];
	
	    static createFrom(source: any = {}) {
	        return new TMDTComboEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.product = source["product"];
	        this.variant = source["variant"];
	        this.combo = source["combo"];
	        this.tp = source["tp"];
	        this.sl = source["sl"];
	    }
	}
	export class WarehouseInfo {
	    key: string;
	    label: string;
	    code: string;
	    default: string;
	
	    static createFrom(source: any = {}) {
	        return new WarehouseInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.label = source["label"];
	        this.code = source["code"];
	        this.default = source["default"];
	    }
	}
	export class ZaloJob {
	    po: string;
	    system: string;
	    customerCode: string;
	    message: string;
	    displayLabel: string;
	
	    static createFrom(source: any = {}) {
	        return new ZaloJob(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.po = source["po"];
	        this.system = source["system"];
	        this.customerCode = source["customerCode"];
	        this.message = source["message"];
	        this.displayLabel = source["displayLabel"];
	    }
	}
	export class ZaloTargetPreview {
	    po: string;
	    configured: boolean;
	    groupName: string;
	    key: string;
	    suggestedKey: string;
	    candidateKeys: string[];
	
	    static createFrom(source: any = {}) {
	        return new ZaloTargetPreview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.po = source["po"];
	        this.configured = source["configured"];
	        this.groupName = source["groupName"];
	        this.key = source["key"];
	        this.suggestedKey = source["suggestedKey"];
	        this.candidateKeys = source["candidateKeys"];
	    }
	}
	export class ZaloTargetQuery {
	    po: string;
	    system: string;
	    customerCode: string;
	
	    static createFrom(source: any = {}) {
	        return new ZaloTargetQuery(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.po = source["po"];
	        this.system = source["system"];
	        this.customerCode = source["customerCode"];
	    }
	}

}

export namespace outlookintake {
	
	export class Account {
	    name: string;
	    email: string;
	
	    static createFrom(source: any = {}) {
	        return new Account(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.email = source["email"];
	    }
	}
	export class PendingItem {
	    file: string;
	    po: string;
	    reason: string;
	
	    static createFrom(source: any = {}) {
	        return new PendingItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.file = source["file"];
	        this.po = source["po"];
	        this.reason = source["reason"];
	    }
	}

}

