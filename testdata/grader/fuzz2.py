import json, subprocess
F={ # phrase -> keyword (string-valued)
"event.account_id":["the customer's own account","the customer's own account at the bank","the customer's account","the account","this account","the sending account","the account the payment is made from","the source account"],
"event.customer.id":["the customer","the customer's id","the customer's identifier"],
"event.customer.segment":["the customer's segment","the segment of the customer"],
"event.customer.age_band":["the customer's age band"],
"event.customer.home_geo":["the customer's usual city or district","the customer's home city or district","the customer's home place","the customer's usual place"],
"event.geo":["the place where this event was made","where this event was made","the city or district where it was made","the place it was made from","the location of this event"],
"event.device_id":["the device used","the device","the device it was made from","the device used for this transfer"],
"event.rail":["the rail","the transfer rail","the rail it was sent by"],
"event.memo":["the memo","the memo the customer wrote","the free text the customer wrote","the customer's memo","the memo on this transfer","the memo of this event"],
"event.counterparty.account_id":["the payee's account","the payee account","the account of the payee","the payee","the account the money is sent to","the receiving account","the payee's account number"],
"event.counterparty.bank":["the payee's bank","the bank of the payee","the bank the money is sent to"],
"event.counterparty.name":["the payee's name","the name of the payee"],
"event.counterparty.first_seen":["the date this customer first paid this payee","the date the customer first paid the payee","the payee's first-seen date"],
"event.agent_id":["the MFS agent who paid the cash out","the MFS agent","the agent","the agent who paid out the cash","the cash-out agent"],
"event.card_id":["the card used","the card","the card it was paid with"],
"event.merchant.id":["the merchant","the merchant's id"],
"event.merchant.category":["the merchant's category","what the merchant sells","the category of the merchant","the merchant category"],
"event.merchant.country":["the merchant's country","the country of the merchant","the merchant country"],
"event.entry_mode":["the entry mode","how the card was used","the card's entry mode"],
"event.biller_category":["the biller category","the kind of bill","what kind of bill it is","the biller's category","the bill's category"],
"event.source":["who paid the salary","the salary's source","the payer of the salary"],
"event.source_country":["where the remittance came from","the remittance's source country","the country the remittance came from"],
"event.old_device_id":["the device before the change","the old device"],
"event.new_device_id":["the device after the change","the new device"],
"event.method":["how the password was reset","the password reset method","the method of the password reset"],
"event.beneficiary.account_id":["the account saved as a payee","the saved payee's account","the beneficiary's account","the account added as a beneficiary"],
"event.beneficiary.bank":["the saved payee's bank","the beneficiary's bank"],
"event.beneficiary.name":["the saved payee's name","the beneficiary's name"],
"event.verdict":["the verdict","the analysts' verdict"],
"event.type":["the event type","the type of the event","the event's type"],
}
OPS=[('is equal to "V1"',"eq","V1"),('is not equal to "V1"',"neq","V1"),('is something other than "V1"',"neq","V1"),
     ('is one of "V1", "V2"',"in",["V1","V2"]),('is one of these: "V1"',"in",["V1"]),('is none of these: "V1"',"not_in",["V1"]),('is none of "V1", "V2"',"not_in",["V1","V2"]),
     ('is missing or null',"is_missing",None),('contains any of these, ignoring case: "V1", "V2"',"contains_any",["V1","V2"]),('equals "V1"',"eq","V1"),('is "V1"',"eq","V1"),('is exactly "V1"',"eq","V1")]
N={ # numeric
"event.amount":["the amount","the amount of this payment","the amount in Taka","the payment's amount","the transfer amount"],
"event.customer.account_age_days":["the days since the customer's account was opened","the customer's account age in days","the age of the customer's account in days","the number of days since the account was opened"],
"event.customer.last_active_days":["the days since the customer was last active before tonight","the number of days since the customer's last activity before tonight","the customer's days since last activity"],
"event.customer.avg_monthly_out":["the customer's average monthly outgoing amount","the customer's average monthly outgoing amount in Taka","the customer's monthly average outgoing"],
"event.ref_seq":["the seq of the earlier event the verdict is about"],
"account.balance":["the account's available balance just before this event","the available balance","the account balance","what the customer could still spend from the account just before this event","the balance available before this payment"],
"txn.hour":["the hour of the day in Dhaka","the hour on the Dhaka clock","the hour a clock in Dhaka showed when the event happened","the Dhaka hour of the event"],
"txn.amount_pct_of_monthly_avg":["the amount as a percentage of the customer's average monthly outgoing amount","the amount's percentage of the customer's monthly average outgoing","the amount as a percent of the customer's average monthly outgoing amount"],
"counterparty.first_seen_days":["the number of days since the customer first paid this payee","how many days ago the customer first paid this payee","the days since this customer first paid the payee"],
"counterparty.mins_since_beneficiary_add":["the minutes since this customer last added this payee as a beneficiary","the number of full minutes since the customer last added this payee as a beneficiary","the minutes since the payee was last added as a beneficiary by this customer"],
}
NOPS=[("is 7 or more","gte",7),("is at least 7","gte",7),("is 7 or less","lte",7),("is no more than 7","lte",7),("is more than 7","gt",7),("is less than 7","lt",7),
      ("is equal to 7","eq",7),("is not equal to 7","neq",7),("is something other than 7","neq",7),("is one of 7, 8","in",[7,8]),("is none of these: 7","not_in",[7]),("is missing or null","is_missing",None),
      ('is equal to the string "7"',"eq","7"),("is equal to the number 7","eq",7),("is -7 or more","gte",-7),("is 7000000000 or less","lte",7000000000),("is exactly 7","eq",7),("is 7","eq",7)]
T=[]
for k,ps in F.items():
    for p in ps:
        for o,op,v in OPS: T.append((f"{p} {o}",k,op,v))
for k,ps in N.items():
    for p in ps:
        for o,op,v in NOPS: T.append((f"{p} {o}",k,op,v))
lines=[f"If {t[0]}, hold it for the analysts as mule activity and keep checking the rest." for t in T]
out=subprocess.run(["bin/probe"],input="\n".join(lines),capture_output=True,text=True).stdout.split("\n")
bad={}
for i,(t,fact,op,val) in enumerate(T):
    head,body=out[2*i],out[2*i+1]
    if head.startswith("ERR"): r="ERR"
    else:
        w=json.loads(body)["when"]
        ok=w.get("fact")==fact and w.get("op")==op and (op=="is_missing" or (w.get("value")==val and type(w.get("value"))==type(val)))
        if ok: continue
        r="WRONG "+json.dumps(w)[:150]
    print(r[:5], t, "| want", fact, op, "|", r[6:] if r!="ERR" else "")
print(len(T))
